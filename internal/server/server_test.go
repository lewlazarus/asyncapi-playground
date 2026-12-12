package server

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/lewlazarus/asyncapi-playground/internal/catalog"
	"github.com/lewlazarus/asyncapi-playground/internal/diag"
	"github.com/lewlazarus/asyncapi-playground/internal/project"
	"github.com/lewlazarus/asyncapi-playground/internal/send"
)

type fakeSender struct {
	reply send.Reply
	err   error
	got   []send.Request
}

func (f *fakeSender) Publish(_ context.Context, r send.Request) (send.Ack, error) {
	f.got = append(f.got, r)
	if r.Stream != "" {
		return send.Ack{Stream: r.Stream, Sequence: 7}, f.err
	}
	return send.Ack{}, f.err
}

func (f *fakeSender) Request(_ context.Context, r send.Request) (send.Reply, error) {
	f.got = append(f.got, r)
	return f.reply, f.err
}

func fixtureConfig(name string) string {
	p, _ := filepath.Abs(filepath.Join("..", "..", "testdata", "projects", name, "asyncapi-gen.yaml"))
	return p
}

type testServer struct {
	*Server
	sender *fakeSender
	h      http.Handler
	opts   *project.Options
}

func newTestServer(t *testing.T, fixture string, conn send.Connection) *testServer {
	t.Helper()
	opts := &project.Options{ConfigPath: fixtureConfig(fixture)}
	c, ds := catalog.LoadProject(*opts)
	if c == nil {
		t.Fatal(ds)
	}
	fs := &fakeSender{}
	s := New(Config{
		Load:       func() (*catalog.Catalog, []diag.Diagnostic) { return catalog.LoadProject(*opts) },
		Sender:     fs,
		Connection: conn,
		ListenHost: "127.0.0.1",
		UI: fstest.MapFS{
			"index.html":    {Data: []byte("<html>ui</html>")},
			"assets/app.js": {Data: []byte("console.log(1)")},
			"assets/big.js": {Data: []byte(bigJS)},
		},
	}, c)
	return &testServer{Server: s, sender: fs, h: s.Handler(), opts: opts}
}

var bigJS = strings.Repeat("console.log(1);\n", 500)

type resp struct {
	code   int
	header http.Header
	body   []byte
}

func (r resp) json(t *testing.T, v any) {
	t.Helper()
	if err := json.Unmarshal(r.body, v); err != nil {
		t.Fatalf("decode %s: %v", r.body, err)
	}
}

func (r resp) diags(t *testing.T) []diag.Diagnostic {
	t.Helper()
	var ds []diag.Diagnostic
	r.json(t, &ds)
	return ds
}

func (ts *testServer) do(method, path string, body any, mod ...func(*http.Request)) resp {
	var rd io.Reader
	if body != nil {
		switch b := body.(type) {
		case string:
			rd = strings.NewReader(b)
		default:
			j, _ := json.Marshal(b)
			rd = bytes.NewReader(j)
		}
	}
	req := httptest.NewRequest(method, "http://127.0.0.1:8090"+path, rd)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for _, m := range mod {
		m(req)
	}
	rec := httptest.NewRecorder()
	ts.h.ServeHTTP(rec, req)
	return resp{code: rec.Code, header: rec.Header(), body: rec.Body.Bytes()}
}

func ptr[T any](v T) *T { return &v }

func TestAPI_Health(t *testing.T) {
	ts := newTestServer(t, "basic-pubsub", send.Connection{})
	r := ts.do("GET", "/api/v1/health", nil)
	if r.code != 200 || strings.TrimSpace(string(r.body)) != `{"status":"ok"}` {
		t.Fatalf("%d %s", r.code, r.body)
	}
}

func TestAPI_Catalog(t *testing.T) {
	ts := newTestServer(t, "features", send.Connection{})
	r := ts.do("GET", "/api/v1/catalog", nil)
	var v catalogView
	r.json(t, &v)
	if r.code != 200 || len(v.Services) != 2 || len(v.Targets) != 9 || len(v.Diagnostics) != 2 {
		t.Fatalf("catalog = %d services %d targets %d diags", len(v.Services), len(v.Targets), len(v.Diagnostics))
	}
	orders := v.Services[0]
	if orders.Document.Path != "specs/orders.json" || orders.Document.ModTime == nil || len(orders.Diagnostics) != 2 {
		t.Errorf("service = %+v", orders)
	}
	badges := map[string]string{}
	for _, tg := range v.Targets {
		badges[tg.Ref] = tg.Badge
	}
	want := map[string]string{
		"orders.askQuote": "request", "orders.publishOrderPlaced": "jetstream",
		"orders.exportOrders": "disabled", "orders.ping": "publish",
	}
	for ref, b := range want {
		if badges[ref] != b {
			t.Errorf("WEB-40 badge %s = %q, want %q", ref, badges[ref], b)
		}
	}
}

func TestAPI_WEB65_CatalogShowsFailedServices(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "asyncapi-gen.yaml"), []byte("version: 1\nservices: [{name: gone}]\n"), 0o644)
	c, _ := catalog.LoadProject(project.Options{ConfigPath: filepath.Join(dir, "asyncapi-gen.yaml")})
	s := New(Config{}, c)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "http://localhost/api/v1/catalog", nil))
	var v catalogView
	_ = json.Unmarshal(rec.Body.Bytes(), &v)
	if v.Services[0].Loaded || v.Services[0].Diagnostics[0].Code != diag.DocumentNotFound {
		t.Errorf("service = %+v", v.Services[0])
	}
}

func TestAPI_Target(t *testing.T) {
	ts := newTestServer(t, "features", send.Connection{})
	r := ts.do("GET", "/api/v1/targets/orders.publishOrderPlaced", nil)
	var v map[string]any
	r.json(t, &v)
	if r.code != 200 || v["stream"] != "ORDERS" || v["goAddressConst"] != "example.com/orders/subjects.OrderPlaced" {
		t.Fatalf("%d %v", r.code, v)
	}
	m := v["messages"].([]any)[0].(map[string]any)
	if m["headers"] == nil || len(m["examples"].([]any)) != 2 || m["skeleton"] == nil {
		t.Errorf("message = %v", m)
	}
	same := v["sameSubject"].(map[string]any)["operations"].([]any)
	if len(same) != 1 || same[0].(map[string]any)["ref"] != "shipping.onOrderPlaced" {
		t.Errorf("WEB-55 same subject = %v", same)
	}

	if r := ts.do("GET", "/api/v1/targets/nope.nothing", nil); r.code != 404 || r.diags(t)[0].Code != diag.UnknownRef {
		t.Errorf("unknown: %d %s", r.code, r.body)
	}
}

func TestAPI_TargetAmbiguousIs400(t *testing.T) {
	dir := t.TempDir()
	doc, _ := os.ReadFile(filepath.Join(filepath.Dir(fixtureConfig("request-reply")), "docs", "asyncapi", "users.yaml"))
	_ = os.WriteFile(filepath.Join(dir, "a.yaml"), doc, 0o644)
	_ = os.WriteFile(filepath.Join(dir, "b.yaml"), doc, 0o644)
	_ = os.WriteFile(filepath.Join(dir, "asyncapi-gen.yaml"), []byte("version: 1\nservices: [{name: a, output: a.yaml}, {name: b, output: b.yaml}]\n"), 0o644)
	c, _ := catalog.LoadProject(project.Options{ConfigPath: filepath.Join(dir, "asyncapi-gen.yaml")})
	rec := httptest.NewRecorder()
	New(Config{}, c).Handler().ServeHTTP(rec, httptest.NewRequest("GET", "http://localhost/api/v1/targets/handleGetUser", nil))
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), diag.AmbiguousRef) {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
}

func TestAPI_Validate(t *testing.T) {
	ts := newTestServer(t, "basic-pubsub", send.Connection{})
	r := ts.do("POST", "/api/v1/validate", send.Input{Target: "billing.onUserCreated", Payload: ptr(`{"user_id":1}`)})
	var v send.Validation
	r.json(t, &v)
	if r.code != 200 || v.Valid || v.Diagnostics[0].Code != diag.PayloadInvalid {
		t.Fatalf("%d %s", r.code, r.body)
	}
	if len(ts.sender.got) != 0 {
		t.Error("WEB-03 validate must not touch NATS")
	}
}

func TestAPI_WEB10_PayloadBytesSentExactly(t *testing.T) {
	ts := newTestServer(t, "basic-pubsub", send.Connection{})
	text := "{\"user_id\":\"u\",  \"email\":\"a@b\",\"plan\":\"pro\",\"created_at\":\"x\"}\n"
	r := ts.do("POST", "/api/v1/send", map[string]any{"target": "billing.onUserCreated", "payload": text})
	if r.code != 200 || string(ts.sender.got[0].Payload) != text {
		t.Fatalf("%d %s / sent %q", r.code, r.body, ts.sender.got[0].Payload)
	}
}

func TestAPI_WEB11_DefaultModeAndJetStream(t *testing.T) {
	ts := newTestServer(t, "features", send.Connection{})
	r := ts.do("POST", "/api/v1/send", map[string]any{"target": "orders.publishOrderPlaced", "headers": map[string][]string{"X-Trace": {"t"}}})
	var res send.Result
	r.json(t, &res)
	if r.code != 200 || res.Mode != "jetstream" || res.Ack == nil || res.Ack.Sequence != 7 {
		t.Fatalf("%d %s", r.code, r.body)
	}
	r = ts.do("POST", "/api/v1/send", map[string]any{"target": "orders.publishOrderPlaced", "core": true, "headers": map[string][]string{"X-Trace": {"t"}}})
	r.json(t, &res)
	if res.Mode != "publish" || res.Ack != nil {
		t.Errorf("core = %s", r.body)
	}
}

func TestAPI_WEB12_StatusCodes(t *testing.T) {
	ts := newTestServer(t, "features", send.Connection{})

	ts.sender.reply = send.Reply{Body: []byte(`{"nope":1}`)}
	r := ts.do("POST", "/api/v1/send", map[string]any{"target": "orders.askQuote", "params": map[string]string{"region": "eu"}})
	var res send.Result
	r.json(t, &res)
	if r.code != 200 || *res.Reply.Valid || res.Diagnostics[0].Code != diag.ReplyInvalid {
		t.Errorf("invalid reply is still 200: %d %s", r.code, r.body)
	}

	if r := ts.do("POST", "/api/v1/send", `{"target": `); r.code != 400 {
		t.Errorf("malformed body: %d", r.code)
	}
	if r := ts.do("POST", "/api/v1/send", map[string]any{"target": "orders.nope"}); r.code != 404 {
		t.Errorf("unknown target: %d", r.code)
	}
	if r := ts.do("POST", "/api/v1/send", map[string]any{"target": "orders.ping", "payload": "{"}); r.code != 400 || r.diags(t)[0].Code != diag.PayloadNotJSON {
		t.Errorf("blocked payload: %d %s", r.code, r.body)
	}

	ts.sender.err = diag.AsError(diag.New(diag.NATSNoResponders, "no responders"))
	r = ts.do("POST", "/api/v1/send", map[string]any{"target": "orders.ping", "mode": "request"})
	if r.code != 502 || r.diags(t)[0].Code != diag.NATSNoResponders {
		t.Errorf("NATS error: %d %s", r.code, r.body)
	}
}

func TestAPI_WEB13_ReloadIsAtomic(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Dir(fixtureConfig("basic-pubsub"))
	_ = os.MkdirAll(filepath.Join(dir, "docs", "asyncapi"), 0o755)
	for _, f := range []string{"asyncapi-gen.yaml", "docs/asyncapi/users.yaml", "docs/asyncapi/billing.yaml"} {
		b, _ := os.ReadFile(filepath.Join(src, f))
		_ = os.WriteFile(filepath.Join(dir, f), b, 0o644)
	}
	opts := project.Options{ConfigPath: filepath.Join(dir, "asyncapi-gen.yaml")}
	c, _ := catalog.LoadProject(opts)
	s := New(Config{Load: func() (*catalog.Catalog, []diag.Diagnostic) { return catalog.LoadProject(opts) }}, c)
	h := s.Handler()
	post := func() reloadView {
		req := httptest.NewRequest("POST", "http://localhost/api/v1/reload", strings.NewReader("{}"))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		var v reloadView
		_ = json.Unmarshal(rec.Body.Bytes(), &v)
		return v
	}

	_ = os.Remove(filepath.Join(dir, "docs", "asyncapi", "billing.yaml"))
	v := post()
	if !v.Reloaded || len(v.Catalog.Targets) != 1 || v.Diagnostics[0].Code != diag.DocumentNotFound {
		t.Fatalf("partial reload = %+v", v)
	}

	_ = os.WriteFile(filepath.Join(dir, "asyncapi-gen.yaml"), []byte("version: 7\n"), 0o644)
	v = post()
	if v.Reloaded || len(v.Catalog.Targets) != 1 || !slices.ContainsFunc(v.Diagnostics, func(d diag.Diagnostic) bool { return d.Code == diag.ConfigVersion }) {
		t.Fatalf("failed reload must keep the previous catalog: %+v", v)
	}
	if s.state().catalog.Service("users") == nil {
		t.Error("previous catalog lost")
	}
}

func TestAPI_Reference(t *testing.T) {
	ts := newTestServer(t, "features", send.Connection{})
	r := ts.do("GET", "/api/v1/reference/orders", nil)
	var idx referenceIndexView
	r.json(t, &idx)
	if r.code != 200 || idx.Service.Info.Title != "Orders Service" || idx.Service.Counts.Operations != 7 ||
		len(idx.Schemas) != 11 || idx.Service.GeneratedBy != "asyncapi-gen" || idx.Servers[1].Usable {
		t.Fatalf("index = %s", r.body)
	}

	r = ts.do("GET", "/api/v1/reference/orders/channels/quotes.region.ask.reply", nil)
	var ch channelView
	r.json(t, &ch)
	if r.code != 200 || !ch.Dynamic || ch.Address != nil || len(ch.Messages) != 2 {
		t.Errorf("WEB-54 reply channel = %s", r.body)
	}
	r = ts.do("GET", "/api/v1/reference/shipping/channels/shipments.eu.updated", nil)
	r.json(t, &ch)
	if len(ch.SameSubject.PatternMatches) != 1 || ch.SameSubject.PatternMatches[0].Ref != "orders.onShipmentUpdated" {
		t.Errorf("WEB-55 pattern match = %s", r.body)
	}

	r = ts.do("GET", "/api/v1/reference/orders/messages/OrderPlaced", nil)
	var m messageView
	r.json(t, &m)
	if r.code != 200 || m.Payload.Ref != "OrderPlaced" || len(m.Operations) != 2 {
		t.Errorf("WEB-56 message = %s", r.body)
	}

	r = ts.do("GET", "/api/v1/reference/orders/schemas/Money", nil)
	var sc schemaView
	r.json(t, &sc)
	if r.code != 200 || sc.GoType != "example.com/orders.Money" || sc.ReferencedBy.Schemas[0] != "OrderPlaced" {
		t.Errorf("WEB-57 schema = %s", r.body)
	}

	r = ts.do("GET", "/api/v1/reference/orders/operations/onAudit", nil)
	if r.code != 200 || !strings.Contains(string(r.body), `"action":"receive"`) {
		t.Errorf("operation = %d %s", r.code, r.body)
	}

	for _, p := range []string{"/api/v1/reference/nope", "/api/v1/reference/orders/schemas/Nope", "/api/v1/reference/orders/widgets/x"} {
		if r := ts.do("GET", p, nil); r.code != 404 {
			t.Errorf("%s: %d", p, r.code)
		}
	}
}

func TestAPI_Documents(t *testing.T) {
	ts := newTestServer(t, "features", send.Connection{})
	raw, _ := os.ReadFile(filepath.Join(filepath.Dir(fixtureConfig("features")), "specs", "orders.json"))
	r := ts.do("GET", "/api/v1/documents/orders", nil)
	if r.code != 200 || !bytes.Equal(r.body, raw) || !strings.HasPrefix(r.header.Get("Content-Type"), "application/json") {
		t.Errorf("own format must be byte for byte: %d", r.code)
	}
	r = ts.do("GET", "/api/v1/documents/orders?format=yaml", nil)
	if r.code != 200 || !strings.HasPrefix(string(r.body), "asyncapi: 3.0.0\nid: urn:example:orders\n") {
		t.Errorf("converted yaml = %s", r.body[:min(80, len(r.body))])
	}
	r = ts.do("GET", "/api/v1/documents/shipping?format=json&pointer=/components/schemas/ShipmentUpdated/required", nil)
	if r.code != 200 || string(r.body) != "[\n  \"shipment_id\"\n]\n" {
		t.Errorf("WEB-58 part = %q", r.body)
	}
	if r := ts.do("GET", "/api/v1/documents/orders?format=xml", nil); r.code != 400 {
		t.Errorf("bad format: %d", r.code)
	}
	if r := ts.do("GET", "/api/v1/documents/orders?pointer=/nope", nil); r.code != 404 {
		t.Errorf("bad pointer: %d", r.code)
	}
}

func TestAPI_Graph(t *testing.T) {
	ts := newTestServer(t, "basic-pubsub", send.Connection{})
	r := ts.do("GET", "/api/v1/graph", nil)
	var g struct {
		Nodes []map[string]any `json:"nodes"`
		Edges []map[string]any `json:"edges"`
	}
	r.json(t, &g)
	if r.code != 200 || len(g.Nodes) != 3 || len(g.Edges) != 2 {
		t.Errorf("graph = %s", r.body)
	}
}

func TestAPI_Search(t *testing.T) {
	ts := newTestServer(t, "features", send.Connection{})
	r := ts.do("GET", "/api/v1/search?q=ORDERPLACED", nil)
	var res []searchResult
	r.json(t, &res)
	kinds := map[string]int{}
	for _, x := range res {
		kinds[x.Kind]++
	}
	if kinds["operation"] != 2 || kinds["message"] != 2 || kinds["schema"] != 2 {
		t.Errorf("WEB-62 results = %+v", res)
	}
	r = ts.do("GET", "/api/v1/search?q=shipments", nil)
	r.json(t, &res)
	if len(res) != 2 || res[0].Kind != "subject" {
		t.Errorf("subjects = %+v", res)
	}
	r = ts.do("GET", "/api/v1/search?q=", nil)
	if strings.TrimSpace(string(r.body)) != "[]" {
		t.Errorf("empty query = %s", r.body)
	}
}

func TestAPI_WEB31_HostHeaderChecked(t *testing.T) {
	ts := newTestServer(t, "basic-pubsub", send.Connection{})
	for host, want := range map[string]int{
		"127.0.0.1:8090": 200, "localhost:8090": 200, "[::1]:8090": 200, "app.localhost": 200, "127.0.0.1": 200,
		"evil.example.com": 421, "evil.example.com:8090": 421, "10.0.0.5:8090": 421, "": 421,
	} {
		r := ts.do("GET", "/api/v1/health", nil, func(r *http.Request) { r.Host = host })
		if r.code != want {
			t.Errorf("Host %q: %d, want %d", host, r.code, want)
		}
	}
	s := New(Config{ListenHost: "192.168.1.20"}, ts.state().catalog)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "http://192.168.1.20:8090/api/v1/health", nil)
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Errorf("configured listen host: %d", rec.Code)
	}
}

func TestAPI_WEB32_ContentTypeAndOrigin(t *testing.T) {
	ts := newTestServer(t, "basic-pubsub", send.Connection{})
	body := map[string]any{"target": "billing.onUserCreated"}
	if r := ts.do("POST", "/api/v1/validate", body, func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") }); r.code != 403 {
		t.Errorf("text/plain: %d", r.code)
	}
	if r := ts.do("POST", "/api/v1/validate", body, func(r *http.Request) { r.Header.Del("Content-Type") }); r.code != 403 {
		t.Errorf("no content type: %d", r.code)
	}
	if r := ts.do("POST", "/api/v1/validate", body, func(r *http.Request) { r.Header.Set("Content-Type", "application/json; charset=utf-8") }); r.code != 200 {
		t.Errorf("json with charset: %d", r.code)
	}
	if r := ts.do("POST", "/api/v1/validate", body, func(r *http.Request) { r.Header.Set("Origin", "https://evil.example.com") }); r.code != 403 {
		t.Errorf("foreign origin: %d", r.code)
	}
	if r := ts.do("POST", "/api/v1/validate", body, func(r *http.Request) { r.Header.Set("Origin", "http://127.0.0.1:8090") }); r.code != 200 {
		t.Errorf("own origin: %d", r.code)
	}
}

func TestAPI_WEB33_BodyLimit(t *testing.T) {
	ts := newTestServer(t, "basic-pubsub", send.Connection{})
	big := `{"target":"billing.onUserCreated","payload":"` + strings.Repeat("x", MaxBodyBytes) + `"}`
	if r := ts.do("POST", "/api/v1/validate", big); r.code != 413 {
		t.Errorf("large body: %d", r.code)
	}
}

func TestAPI_WEB34_NoCredentialsInResponses(t *testing.T) {
	ts := newTestServer(t, "basic-pubsub", send.Connection{URL: "nats://admin:hunter2@127.0.0.1:4222"})
	for _, r := range []resp{
		ts.do("GET", "/api/v1/catalog", nil),
		ts.do("POST", "/api/v1/send", map[string]any{"target": "billing.onUserCreated"}),
	} {
		if bytes.Contains(r.body, []byte("hunter2")) || bytes.Contains(r.body, []byte("admin")) {
			t.Errorf("credentials leaked: %s", r.body)
		}
	}
	var v catalogView
	ts.do("GET", "/api/v1/catalog", nil).json(t, &v)
	if v.Connection.URL != "nats://127.0.0.1:4222" {
		t.Errorf("connection = %+v", v.Connection)
	}
}

func TestAPI_WEB35_SecurityHeaders(t *testing.T) {
	ts := newTestServer(t, "basic-pubsub", send.Connection{})
	for _, p := range []string{"/api/v1/health", "/", "/api/v1/nope"} {
		r := ts.do("GET", p, nil)
		if r.header.Get("Content-Security-Policy") != "default-src 'self'" || r.header.Get("X-Content-Type-Options") != "nosniff" ||
			r.header.Get("Referrer-Policy") != "no-referrer" {
			t.Errorf("%s headers = %v", p, r.header)
		}
	}
}

func TestAPI_WEB36_NoRawSubject(t *testing.T) {
	ts := newTestServer(t, "basic-pubsub", send.Connection{})
	r := ts.do("POST", "/api/v1/send", map[string]any{"target": "billing.onUserCreated", "subject": "anything.else"})
	if r.code != 400 || r.diags(t)[0].Code != diag.SubjectNotAllowed {
		t.Errorf("subject override: %d %s", r.code, r.body)
	}
	if r := ts.do("POST", "/api/v1/publish", map[string]any{"subject": "x"}); r.code != 404 {
		t.Errorf("raw endpoint: %d", r.code)
	}
	if len(ts.sender.got) != 0 {
		t.Error("nothing may be sent")
	}
}

func TestAPI_UI(t *testing.T) {
	ts := newTestServer(t, "basic-pubsub", send.Connection{})
	if r := ts.do("GET", "/", nil); r.code != 200 || string(r.body) != "<html>ui</html>" {
		t.Errorf("index: %d %s", r.code, r.body)
	}
	if r := ts.do("GET", "/assets/app.js", nil); r.code != 200 || string(r.body) != "console.log(1)" {
		t.Errorf("asset: %d", r.code)
	}
	if r := ts.do("GET", "/explorer", nil); r.code != 200 || string(r.body) != "<html>ui</html>" {
		t.Errorf("client route: %d %s", r.code, r.body)
	}
	if r := ts.do("GET", "/assets/missing.js", nil); r.code != 404 {
		t.Errorf("missing asset: %d", r.code)
	}
}

func TestAPI_WEB14_UICacheHeaders(t *testing.T) {
	ts := newTestServer(t, "basic-pubsub", send.Connection{})
	for p, want := range map[string]string{
		"/":              "no-cache",
		"/index.html":    "no-cache",
		"/explorer":      "no-cache",
		"/assets/app.js": "public, max-age=31536000, immutable",
	} {
		if got := ts.do("GET", p, nil).header.Get("Cache-Control"); got != want {
			t.Errorf("%s Cache-Control = %q, want %q", p, got, want)
		}
	}
}

func TestAPI_WEB14_UIContentTypes(t *testing.T) {
	ts := newTestServer(t, "basic-pubsub", send.Connection{})
	for p, want := range map[string]string{
		"/":              "text/html; charset=utf-8",
		"/explorer":      "text/html; charset=utf-8",
		"/assets/app.js": "text/javascript; charset=utf-8",
	} {
		if got := ts.do("GET", p, nil).header.Get("Content-Type"); got != want {
			t.Errorf("%s Content-Type = %q, want %q", p, got, want)
		}
	}
}

func TestAPI_WEB15_UIGzip(t *testing.T) {
	ts := newTestServer(t, "basic-pubsub", send.Connection{})
	gz := func(enc string) func(*http.Request) {
		return func(r *http.Request) { r.Header.Set("Accept-Encoding", enc) }
	}

	r := ts.do("GET", "/assets/big.js", nil, gz("gzip, deflate, br"))
	if r.code != 200 || r.header.Get("Content-Encoding") != "gzip" {
		t.Fatalf("big asset: %d, Content-Encoding %q", r.code, r.header.Get("Content-Encoding"))
	}
	if ct := r.header.Get("Content-Type"); !strings.HasPrefix(ct, "text/javascript") {
		t.Errorf("Content-Type = %q", ct)
	}
	if got := r.header.Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
		t.Errorf("Cache-Control = %q", got)
	}
	if len(r.body) >= len(bigJS) {
		t.Errorf("compressed %d bytes, original %d", len(r.body), len(bigJS))
	}
	zr, err := gzip.NewReader(bytes.NewReader(r.body))
	if err != nil {
		t.Fatal(err)
	}
	if plain, err := io.ReadAll(zr); err != nil || string(plain) != bigJS {
		t.Errorf("decompressed body differs: %v", err)
	}

	for name, enc := range map[string]string{"none": "", "identity": "identity", "q=0": "gzip;q=0", "star q=0": "*;q=0"} {
		r := ts.do("GET", "/assets/big.js", nil, gz(enc))
		if r.header.Get("Content-Encoding") != "" || string(r.body) != bigJS {
			t.Errorf("%s: sent compressed", name)
		}
	}
	if r := ts.do("GET", "/assets/app.js", nil, gz("gzip")); r.header.Get("Content-Encoding") != "" || string(r.body) != "console.log(1)" {
		t.Errorf("small asset was compressed")
	}
	for _, p := range []string{"/", "/explorer", "/assets/big.js", "/assets/app.js"} {
		if got := ts.do("GET", p, nil, gz("gzip")).header.Get("Vary"); got != "Accept-Encoding" {
			t.Errorf("%s Vary = %q", p, got)
		}
	}
}

func TestAcceptsGzip(t *testing.T) {
	for h, want := range map[string]bool{
		"":              false,
		"gzip":          true,
		"GZIP":          true,
		"deflate, gzip": true,
		"gzip;q=0.5":    true,
		"gzip; q=0":     false,
		"gzip;q=0.0":    false,
		"*":             true,
		"*;q=0":         false,
		"*, gzip;q=0":   false,
		"br, identity":  false,
		"x-gzip":        false,
	} {
		if got := acceptsGzip(h); got != want {
			t.Errorf("acceptsGzip(%q) = %v, want %v", h, got, want)
		}
	}
}
