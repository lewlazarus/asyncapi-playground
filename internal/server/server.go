// Package server serves the JSON API and the embedded web UI, with the
// protections a local, unauthenticated tool needs.
package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/lewlazarus/asyncapi-playground/internal/catalog"
	"github.com/lewlazarus/asyncapi-playground/internal/diag"
	"github.com/lewlazarus/asyncapi-playground/internal/payload"
	"github.com/lewlazarus/asyncapi-playground/internal/send"
)

// MaxBodyBytes limits request bodies.
const MaxBodyBytes = 1 << 20

// Config wires the server to the rest of the program.
type Config struct {
	// Load reads the project again for a reload. A nil catalog means the
	// project could not be loaded at all.
	Load       func() (*catalog.Catalog, []diag.Diagnostic)
	Sender     send.Sender
	Connection send.Connection
	// ListenHost is the host of the listen address. Requests may name it in
	// their Host header in addition to the loopback names.
	ListenHost string
	// UI holds the built web UI; index.html is served for unknown paths.
	UI fs.FS
}

// Server is the HTTP server state.
type Server struct {
	cfg Config
	mu  sync.RWMutex
	st  *state
	gz  *gzipCache
}

type state struct {
	catalog  *catalog.Catalog
	pipeline *send.Pipeline
}

// New returns a server for an already loaded catalog.
func New(cfg Config, c *catalog.Catalog) *Server {
	s := &Server{cfg: cfg}
	if cfg.UI != nil {
		s.gz = &gzipCache{ui: cfg.UI}
	}
	s.st = s.newState(c)
	return s
}

func (s *Server) newState(c *catalog.Catalog) *state {
	return &state{
		catalog: c,
		pipeline: &send.Pipeline{
			Catalog:    c,
			Validator:  payload.NewValidator(),
			Sender:     s.cfg.Sender,
			Connection: s.cfg.Connection,
		},
	}
}

func (s *Server) state() *state {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.st
}

// Handler returns the HTTP handler with every protection applied.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/health", s.health)
	mux.HandleFunc("GET /api/v1/catalog", s.catalog)
	mux.HandleFunc("GET /api/v1/targets/{ref}", s.target)
	mux.HandleFunc("POST /api/v1/validate", s.validate)
	mux.HandleFunc("POST /api/v1/send", s.send)
	mux.HandleFunc("POST /api/v1/reload", s.reload)
	mux.HandleFunc("GET /api/v1/reference/{service}", s.referenceIndex)
	mux.HandleFunc("GET /api/v1/reference/{service}/{kind}/{id}", s.referenceEntry)
	mux.HandleFunc("GET /api/v1/documents/{service}", s.document)
	mux.HandleFunc("GET /api/v1/graph", s.graph)
	mux.HandleFunc("GET /api/v1/search", s.search)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "no such endpoint")
	})
	if s.cfg.UI != nil {
		mux.Handle("/", s.ui())
	}
	return s.protect(mux)
}

// protect applies the local-only rules to every request.
func (s *Server) protect(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")

		if !s.allowedHost(r.Host) {
			writeError(w, http.StatusMisdirectedRequest, "host "+r.Host+" is not allowed; open the playground through localhost")
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
				writeError(w, http.StatusForbidden, "requests must have Content-Type: application/json")
				return
			}
			if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host && origin != "https://"+r.Host {
				writeError(w, http.StatusForbidden, "cross-origin requests are not allowed")
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, MaxBodyBytes)
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) allowedHost(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.TrimSuffix(strings.Trim(host, "[]"), ".")
	if host == "" {
		return false
	}
	if strings.EqualFold(host, "localhost") || strings.HasSuffix(strings.ToLower(host), ".localhost") {
		return true
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return true
	}
	lh := strings.Trim(s.cfg.ListenHost, "[]")
	return lh != "" && strings.EqualFold(host, lh)
}

func (s *Server) ui() http.Handler {
	files := http.FileServerFS(s.cfg.UI)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if p == "" {
			p = "index.html"
		}
		name := p
		_, err := fs.Stat(s.cfg.UI, p)
		if err != nil {
			if path.Ext(p) != "" {
				http.NotFound(w, r)
				return
			}
			// Client-side routes get the app's entry page.
			r = r.Clone(r.Context())
			r.URL.Path = "/"
			name = "index.html"
		}
		// Built assets have content-hashed names, so they never change. The
		// entry page must be checked every time, or a browser keeps running
		// the UI of an older binary.
		if err == nil && strings.HasPrefix(p, "assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		w.Header().Set("Vary", "Accept-Encoding")
		if ct, ok := uiTypes[path.Ext(name)]; ok {
			w.Header().Set("Content-Type", ct)
		}
		// A request for /index.html is left to the file server, which
		// redirects it to /.
		if !strings.HasSuffix(r.URL.Path, "/index.html") && acceptsGzip(r.Header.Get("Accept-Encoding")) {
			if data := s.gz.get(name); data != nil {
				w.Header().Set("Content-Encoding", "gzip")
				http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(data))
				return
			}
		}
		files.ServeHTTP(w, r)
	})
}

// uiTypes are the content types of UI files. They are fixed here because
// the mime package also reads the operating system's registry, which on some
// systems names other types (for example application/javascript for .js).
var uiTypes = map[string]string{
	".html":  "text/html; charset=utf-8",
	".js":    "text/javascript; charset=utf-8",
	".mjs":   "text/javascript; charset=utf-8",
	".css":   "text/css; charset=utf-8",
	".json":  "application/json",
	".map":   "application/json",
	".svg":   "image/svg+xml",
	".png":   "image/png",
	".ico":   "image/x-icon",
	".woff2": "font/woff2",
	".txt":   "text/plain; charset=utf-8",
	".md":    "text/markdown; charset=utf-8",
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

// writeDiagnostics writes an error response in the diagnostic JSON format.
func writeDiagnostics(w http.ResponseWriter, status int, ds []diag.Diagnostic) {
	if ds == nil {
		ds = []diag.Diagnostic{}
	}
	writeJSON(w, status, ds)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeDiagnostics(w, status, []diag.Diagnostic{{Severity: diag.SeverityError, Message: msg}})
}

// decode reads a JSON request body into v.
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(v); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeError(w, http.StatusRequestEntityTooLarge, "request body is larger than 1 MiB")
			return false
		}
		writeError(w, http.StatusBadRequest, "malformed request body: "+err.Error())
		return false
	}
	if dec.More() {
		writeError(w, http.StatusBadRequest, "malformed request body: unexpected data after the JSON object")
		return false
	}
	return true
}
