// Command asyncapi-playground serves a local web UI for sending schema-checked
// test messages to the NATS subjects described by asyncapi-gen's documents.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"github.com/lewlazarus/asyncapi-playground/internal/broker/nats"
	"github.com/lewlazarus/asyncapi-playground/internal/catalog"
	"github.com/lewlazarus/asyncapi-playground/internal/diag"
	"github.com/lewlazarus/asyncapi-playground/internal/project"
	"github.com/lewlazarus/asyncapi-playground/internal/send"
	"github.com/lewlazarus/asyncapi-playground/internal/server"
	"github.com/lewlazarus/asyncapi-playground/ui"
)

// Set with -ldflags "-X main.version=... -X main.commit=..." in release builds.
var (
	version = ""
	commit  = ""
)

const (
	exitOK       = 0
	exitNoLoad   = 2
	exitUsage    = 3
	exitInternal = 4
)

const defaultListen = "127.0.0.1:8090"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Environ(), os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

type stringList []string

func (s *stringList) String() string     { return strings.Join(*s, ",") }
func (s *stringList) Set(v string) error { *s = append(*s, v); return nil }

type options struct {
	config      string
	services    stringList
	outDir      string
	listen      string
	allowRemote bool
	open        bool
	diagnostics string

	serverName string
	nats       nats.Options
	natsURL    string
}

func usage(fs *flag.FlagSet, w io.Writer) func() {
	return func() {
		fmt.Fprint(w, `Usage:
  asyncapi-playground [flags]
  asyncapi-playground version

Serves a local web UI for sending schema-checked test messages to the NATS
subjects in the documents asyncapi-gen generated.

Flags:
`)
		fs.PrintDefaults()
	}
}

func parseFlags(args []string, env map[string]string, stderr io.Writer) (*options, []string, error) {
	o := &options{}
	fs := flag.NewFlagSet("asyncapi-playground", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = usage(fs, stderr)

	fs.StringVar(&o.config, "config", project.DefaultConfig, "asyncapi-gen config to read")
	fs.StringVar(&o.config, "c", project.DefaultConfig, "shorthand for --config")
	fs.Var(&o.services, "service", "load only this service (repeatable)")
	fs.Var(&o.services, "s", "shorthand for --service")
	fs.StringVar(&o.outDir, "out-dir", "", "override output.dir of the config")
	fs.StringVar(&o.listen, "listen", defaultListen, "listen address; a non-loopback address needs --allow-remote")
	fs.BoolVar(&o.allowRemote, "allow-remote", false, "allow a non-loopback listen address")
	fs.BoolVar(&o.open, "open", false, "open the UI in the default browser")
	fs.StringVar(&o.diagnostics, "diagnostics", "text", "format of start-up diagnostics: text or json")

	fs.StringVar(&o.serverName, "server", "", "use this named server from the documents instead of the first NATS one")
	fs.StringVar(&o.natsURL, "nats-url", env["NATS_URL"], "NATS URL to use instead of the documents' servers (env NATS_URL)")
	fs.StringVar(&o.nats.Creds, "creds", env["NATS_CREDS"], "NATS credentials file (env NATS_CREDS)")
	fs.StringVar(&o.nats.NKey, "nkey", env["NATS_NKEY"], "NATS NKey seed file (env NATS_NKEY)")
	fs.StringVar(&o.nats.User, "user", env["NATS_USER"], "NATS user (env NATS_USER)")
	fs.StringVar(&o.nats.Password, "password", env["NATS_PASSWORD"], "NATS password (env NATS_PASSWORD)")
	fs.StringVar(&o.nats.Token, "token", env["NATS_TOKEN"], "NATS token (env NATS_TOKEN)")
	fs.StringVar(&o.nats.TLSCA, "tlsca", "", "TLS CA certificate file")
	fs.StringVar(&o.nats.TLSCert, "tlscert", "", "TLS client certificate file")
	fs.StringVar(&o.nats.TLSKey, "tlskey", "", "TLS client key file")

	if err := fs.Parse(args); err != nil {
		return nil, nil, err
	}
	if o.diagnostics != "text" && o.diagnostics != "json" {
		return nil, nil, fmt.Errorf(`--diagnostics must be "text" or "json", got %q`, o.diagnostics)
	}
	if (o.nats.TLSCert == "") != (o.nats.TLSKey == "") {
		return nil, nil, errors.New("--tlscert and --tlskey must be given together")
	}
	return o, fs.Args(), nil
}

func envMap(env []string) map[string]string {
	m := make(map[string]string, len(env))
	for _, kv := range env {
		if k, v, ok := strings.Cut(kv, "="); ok {
			m[k] = v
		}
	}
	return m
}

// run is the whole program; main only adds the process environment.
func run(ctx context.Context, args, env []string, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "version" {
		if len(args) > 1 {
			fmt.Fprintln(stderr, "asyncapi-playground: version takes no arguments")
			return exitUsage
		}
		printVersion(stdout)
		return exitOK
	}

	o, rest, err := parseFlags(args, envMap(env), stderr)
	if errors.Is(err, flag.ErrHelp) {
		return exitOK
	}
	if err != nil {
		if !strings.Contains(err.Error(), "flag provided but not defined") && !strings.Contains(err.Error(), "invalid value") {
			fmt.Fprintln(stderr, "asyncapi-playground:", err)
		}
		return exitUsage
	}
	if len(rest) > 0 {
		fmt.Fprintf(stderr, "asyncapi-playground: unknown command %q (the only command is \"version\")\n", rest[0])
		return exitUsage
	}

	listenHost, _, err := net.SplitHostPort(o.listen)
	if err != nil {
		fmt.Fprintf(stderr, "asyncapi-playground: invalid --listen %q: %v\n", o.listen, err)
		return exitUsage
	}
	remote := !isLoopback(listenHost)
	if remote && !o.allowRemote {
		fmt.Fprintf(stderr, "asyncapi-playground: --listen %s is not a loopback address; pass --allow-remote to accept connections from other machines\n", o.listen)
		return exitUsage
	}

	popts := project.Options{ConfigPath: o.config, OutDir: o.outDir, Services: o.services}
	load := func() (*catalog.Catalog, []diag.Diagnostic) { return catalog.LoadProject(popts) }
	cat, ds := load()
	printDiagnostics(stderr, o.diagnostics, ds)
	if cat == nil {
		return exitNoLoad
	}

	sender := nats.New(o.nats)
	defer sender.Close()
	srv := server.New(server.Config{
		Load:       load,
		Sender:     sender,
		Connection: send.Connection{ServerName: o.serverName, URL: o.natsURL},
		ListenHost: listenHost,
		UI:         ui.Dist(),
	}, cat)

	ln, err := net.Listen("tcp", o.listen)
	if err != nil {
		fmt.Fprintf(stderr, "asyncapi-playground: cannot listen on %s: %v\n", o.listen, err)
		return exitInternal
	}
	url := "http://" + displayAddr(ln.Addr().(*net.TCPAddr), listenHost)
	if remote {
		fmt.Fprintln(stderr, "asyncapi-playground: WARNING: listening on a non-loopback address without authentication;")
		fmt.Fprintln(stderr, "  anyone who can reach it can publish messages with this server's NATS credentials.")
	}
	fmt.Fprintf(stderr, "asyncapi-playground: serving %s (%d of %d services loaded)\n", url, len(cat.LoadedServices()), len(cat.Services))

	hs := &http.Server{Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}
	errc := make(chan error, 1)
	go func() { errc <- hs.Serve(ln) }()
	if o.open {
		go openBrowser(url, stderr)
	}

	select {
	case <-ctx.Done():
	case err := <-errc:
		fmt.Fprintln(stderr, "asyncapi-playground: server stopped:", err)
		return exitInternal
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := hs.Shutdown(shutdown); err != nil {
		fmt.Fprintln(stderr, "asyncapi-playground: shutdown:", err)
	}
	fmt.Fprintln(stderr, "asyncapi-playground: stopped")
	return exitOK
}

func isLoopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func displayAddr(addr *net.TCPAddr, listenHost string) string {
	host := listenHost
	if host == "" || addr.IP.IsUnspecified() {
		host = "localhost"
	}
	return net.JoinHostPort(host, fmt.Sprint(addr.Port))
}

func printDiagnostics(w io.Writer, format string, ds []diag.Diagnostic) {
	if format == "json" {
		_ = diag.WriteJSON(w, ds)
		return
	}
	_ = diag.WriteText(w, ds)
}

func printVersion(w io.Writer) {
	v, c := version, commit
	if info, ok := debug.ReadBuildInfo(); ok {
		if v == "" && info.Main.Version != "" {
			v = info.Main.Version
		}
		for _, s := range info.Settings {
			if s.Key == "vcs.revision" && c == "" {
				c = s.Value
			}
		}
	}
	if v == "" {
		v = "(devel)"
	}
	fmt.Fprintf(w, "asyncapi-playground %s\n", v)
	if c != "" {
		fmt.Fprintf(w, "commit: %s\n", c)
	}
	fmt.Fprintf(w, "go: %s\n", runtime.Version())
	fmt.Fprintf(w, "asyncapi: %s\n", catalog.AsyncAPIVersion)
	fmt.Fprintf(w, "asyncapi-gen config version: %d\n", project.SupportedVersion)
}

func openBrowser(url string, stderr io.Writer) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Run(); err != nil {
		fmt.Fprintf(stderr, "asyncapi-playground: cannot open a browser: %v\n", err)
	}
}
