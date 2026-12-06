package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

// syncBuffer is a goroutine-safe buffer for the server's stderr.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func fixture(name string) string {
	p, _ := filepath.Abs(filepath.Join("..", "..", "testdata", "projects", name, "asyncapi-gen.yaml"))
	return p
}

func runSync(t *testing.T, args []string, env []string) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := run(context.Background(), args, env, &out, &errOut)
	return code, out.String(), errOut.String()
}

var urlRe = regexp.MustCompile(`serving (http://\S+)`)

// startServer runs the program until the test ends and returns its URL.
func startServer(t *testing.T, args []string, env []string) (string, *syncBuffer) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	stderr := &syncBuffer{}
	done := make(chan int, 1)
	go func() { done <- run(ctx, args, env, io.Discard, stderr) }()
	t.Cleanup(func() {
		cancel()
		select {
		case code := <-done:
			if code != exitOK {
				t.Errorf("exit code after cancel = %d", code)
			}
		case <-time.After(10 * time.Second):
			t.Error("server did not stop")
		}
	})
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if m := urlRe.FindStringSubmatch(stderr.String()); m != nil {
			return m[1], stderr
		}
		select {
		case code := <-done:
			t.Fatalf("run exited with %d: %s", code, stderr.String())
		case <-time.After(10 * time.Millisecond):
		}
	}
	t.Fatalf("server did not start: %s", stderr.String())
	return "", nil
}

func TestCLI_Version(t *testing.T) {
	code, out, _ := runSync(t, []string{"version"}, nil)
	if code != exitOK || !strings.Contains(out, "asyncapi-playground ") || !strings.Contains(out, "asyncapi: 3.0.0") ||
		!strings.Contains(out, "asyncapi-gen config version: 1") || !strings.Contains(out, "go: go1.") {
		t.Errorf("code %d, output:\n%s", code, out)
	}
	if code, _, _ := runSync(t, []string{"version", "x"}, nil); code != exitUsage {
		t.Errorf("version with args: %d", code)
	}
}

func TestCLI_UsageErrors(t *testing.T) {
	for name, args := range map[string][]string{
		"unknown flag":       {"--nope"},
		"bad diagnostics":    {"--diagnostics", "xml"},
		"unknown command":    {"pub"},
		"bad listen":         {"--listen", "nonsense"},
		"tls half":           {"--tlscert", "a.pem"},
		"WEB30 not loopback": {"--listen", "0.0.0.0:0", "-c", fixture("basic-pubsub")},
	} {
		t.Run(name, func(t *testing.T) {
			if code, _, errOut := runSync(t, args, nil); code != exitUsage {
				t.Errorf("code = %d, stderr: %s", code, errOut)
			}
		})
	}
	if code, _, _ := runSync(t, []string{"-h"}, nil); code != exitOK {
		t.Errorf("-h: %d", code)
	}
}

func TestCLI_CLI01_NothingLoadedExits2(t *testing.T) {
	code, _, errOut := runSync(t, []string{"-c", filepath.Join(t.TempDir(), "asyncapi-gen.yaml"), "--listen", "127.0.0.1:0"}, nil)
	if code != exitNoLoad || !strings.Contains(errOut, "PG1001") {
		t.Errorf("code %d, stderr: %s", code, errOut)
	}
	code, _, errOut = runSync(t, []string{"-c", fixture("basic-pubsub"), "-s", "nope", "--diagnostics", "json", "--listen", "127.0.0.1:0"}, nil)
	var ds []map[string]any
	if code != exitNoLoad || json.Unmarshal([]byte(errOut), &ds) != nil || ds[0]["code"] != "PG1005" {
		t.Errorf("code %d, stderr: %s", code, errOut)
	}
}

func TestCLI_ListenAddressUnavailableExits4(t *testing.T) {
	url, _ := startServer(t, []string{"-c", fixture("basic-pubsub"), "--listen", "127.0.0.1:0"}, nil)
	addr := strings.TrimPrefix(url, "http://")
	code, _, errOut := runSync(t, []string{"-c", fixture("basic-pubsub"), "--listen", addr}, nil)
	if code != exitInternal {
		t.Errorf("code %d, stderr: %s", code, errOut)
	}
}

func TestCLI_ServesAndStopsOnCancel(t *testing.T) {
	url, stderr := startServer(t, []string{"-c", fixture("basic-pubsub"), "--listen", "127.0.0.1:0"}, nil)
	resp, err := http.Get(url + "/api/v1/catalog")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var v struct {
		Targets []struct{ Ref string } `json:"targets"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&v)
	if resp.StatusCode != 200 || len(v.Targets) != 2 {
		t.Errorf("catalog %d: %+v", resp.StatusCode, v)
	}
	if !strings.Contains(stderr.String(), "(2 of 2 services loaded)") {
		t.Errorf("stderr: %s", stderr)
	}
	page, err := http.Get(url + "/")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(page.Body)
	page.Body.Close()
	if !strings.Contains(string(body), "asyncapi-playground") {
		t.Errorf("embedded UI: %s", body)
	}
}

func TestCLI_CLI01_PartialLoadStillServes(t *testing.T) {
	url, stderr := startServer(t, []string{"-c", fixture("features"), "--listen", "127.0.0.1:0", "--out-dir", t.TempDir()}, nil)
	if !strings.Contains(stderr.String(), "PG1004") || !strings.Contains(stderr.String(), "(1 of 2 services loaded)") {
		t.Errorf("stderr: %s", stderr)
	}
	resp, err := http.Get(url + "/api/v1/health")
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("health: %v", err)
	}
	resp.Body.Close()
}

func TestCLI_WEB30_AllowRemoteWarns(t *testing.T) {
	_, stderr := startServer(t, []string{"-c", fixture("basic-pubsub"), "--listen", "0.0.0.0:0", "--allow-remote"}, nil)
	if !strings.Contains(stderr.String(), "WARNING") || !strings.Contains(stderr.String(), "http://localhost:") {
		t.Errorf("stderr: %s", stderr)
	}
}

func TestCLI_CLI22_EnvironmentPassedIn(t *testing.T) {
	url, stderr := startServer(t, []string{"-c", fixture("basic-pubsub"), "--listen", "127.0.0.1:0"},
		[]string{"NATS_URL=nats://u:pw@127.0.0.1:1", "NATS_PASSWORD=topsecret"})
	resp, err := http.Get(url + "/api/v1/catalog")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(body), `"url":"nats://127.0.0.1:1"`) {
		t.Errorf("connection from env: %s", body)
	}
	if strings.Contains(string(body)+stderr.String(), "topsecret") || strings.Contains(string(body), "u:pw") {
		t.Error("MSG-41 secrets leaked")
	}

	code, _, _ := runSync(t, []string{"-c", fixture("basic-pubsub"), "--listen", "127.0.0.1:0", "--nats-url", "x", "-h"}, []string{"NATS_URL=y"})
	if code != exitOK {
		t.Errorf("-h: %d", code)
	}
}
