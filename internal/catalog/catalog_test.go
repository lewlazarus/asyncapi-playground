package catalog

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/lewlazarus/asyncapi-playground/internal/diag"
	"github.com/lewlazarus/asyncapi-playground/internal/project"
)

func fixture(name string) string {
	p, _ := filepath.Abs(filepath.Join("..", "..", "testdata", "projects", name, "asyncapi-gen.yaml"))
	return p
}

func load(t *testing.T, name string) *Catalog {
	t.Helper()
	c, ds := LoadProject(project.Options{ConfigPath: fixture(name)})
	if c == nil {
		t.Fatalf("load %s: %v", name, ds)
	}
	return c
}

func codes(ds []diag.Diagnostic) []string {
	var out []string
	for _, d := range ds {
		out = append(out, d.Code)
	}
	return out
}

func refs(ops []*Operation) []string {
	var out []string
	for _, op := range ops {
		out = append(out, op.Ref())
	}
	return out
}

// tempProject writes a config with one service "svc" and its document.
func tempProject(t *testing.T, docName, doc string) *Catalog {
	t.Helper()
	dir := t.TempDir()
	cfg := "version: 1\nservices:\n  - name: svc\n    output: " + docName + "\n"
	if err := os.WriteFile(filepath.Join(dir, "asyncapi-gen.yaml"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	if doc != "" {
		if err := os.WriteFile(filepath.Join(dir, docName), []byte(doc), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	c, ds := LoadProject(project.Options{ConfigPath: filepath.Join(dir, "asyncapi-gen.yaml")})
	if c == nil {
		t.Fatalf("load: %v", ds)
	}
	return c
}

func TestCatalog_GoldenBasicPubsub(t *testing.T) {
	c := load(t, "basic-pubsub")
	if len(c.Diagnostics) != 0 {
		t.Fatalf("diagnostics: %v", c.Diagnostics)
	}
	users, billing := c.Services[0], c.Services[1]
	if users.Name != "users" || billing.Name != "billing" {
		t.Fatalf("IN-24 config order: %s, %s", users.Name, billing.Name)
	}
	if users.Info.Title != "Users Service" || users.Info.Version != "1.0.0" || users.Format != "yaml" {
		t.Errorf("info = %+v", users.Info)
	}
	if len(users.Servers) != 1 || users.Servers[0].Name != "local" || users.Servers[0].URL() != "nats://localhost:4222" {
		t.Errorf("servers = %+v", users.Servers)
	}
	op := billing.Operation("onUserCreated")
	if op.Action != "receive" || op.Queue != "billing" || op.Address() != "users.created" || op.DefaultMode() != ModePublish {
		t.Errorf("op = %+v", op)
	}
	if op.GoSymbol != "example.com/shop/services/billing.(*Handler).OnUserCreated" {
		t.Errorf("x-go-symbol = %q", op.GoSymbol)
	}
	m := op.Messages[0]
	if m.Name != "UserCreated" || m.ContentType != "application/json" || m.PayloadPointer != "/components/messages/UserCreated/payload" {
		t.Errorf("message = %+v", m)
	}
	if len(m.Examples) != 1 || m.Examples[0].Payload.Get("plan").StringOr("") != "free" {
		t.Errorf("examples = %+v", m.Examples)
	}
	if plan := billing.Schema("Plan"); plan.GoType != "example.com/shop/contracts/events.Plan" ||
		!slices.Equal(plan.ReferencedBySchemas, []string{"UserCreated"}) {
		t.Errorf("Plan = %+v", plan)
	}
	if uc := billing.Schema("UserCreated"); !slices.Equal(uc.ReferencedByMessages, []string{"UserCreated"}) {
		t.Errorf("UserCreated refs = %+v", uc.ReferencedByMessages)
	}
}

func TestCatalog_IN33_IN35_SameSubjectSeparateTargets(t *testing.T) {
	c := load(t, "basic-pubsub")
	if got := refs(c.Targets()); !slices.Equal(got, []string{"users.publishUserCreated", "billing.onUserCreated"}) {
		t.Fatalf("targets = %v", got)
	}
	e := c.Subject("users.created")
	if e == nil || !slices.Equal(refs(e.Operations), []string{"users.publishUserCreated", "billing.onUserCreated"}) {
		t.Fatalf("subject index = %+v", e)
	}
}

func TestCatalog_IN30_IN31_IN32_RequestReplyGolden(t *testing.T) {
	c := load(t, "request-reply")
	s := c.Services[0]
	if s.Info.Title != "users" || len(s.Servers) != 0 {
		t.Errorf("service = %+v", s)
	}
	op := s.Operation("handleGetUser")
	if !op.IsTarget() || op.DefaultMode() != ModeRequest || !slices.Equal(op.Modes(), []Mode{ModePublish, ModeRequest}) {
		t.Errorf("op target=%v mode=%v", op.IsTarget(), op.DefaultMode())
	}
	if op.Reply == nil || op.Reply.Channel.Address != nil || len(op.Reply.Messages) != 1 || op.Reply.Messages[0].Name != "GetUserResponse" {
		t.Fatalf("reply = %+v", op.Reply)
	}
	if got := refs(c.Targets()); !slices.Equal(got, []string{"users.handleGetUser"}) {
		t.Errorf("IN-32 reply channel must not be a target: %v", got)
	}
	reply := s.Channel("users.get.reply")
	if reply.Address != nil || reply.Template != nil {
		t.Errorf("reply channel = %+v", reply)
	}
}

func TestCatalog_GoldenAddressRefs(t *testing.T) {
	c := load(t, "address-refs")
	op := c.Services[0].Operation("publishStatus")
	if op.GoAddressConst != "example.com/orders/subjects.OrderStatus" {
		t.Errorf("x-go-address-const = %q", op.GoAddressConst)
	}
	if ps := op.Channel.Parameters; len(ps) != 1 || ps[0].Name != "orderId" || ps[0].Description != "Order identifier" {
		t.Errorf("parameters = %+v", ps)
	}
}

func TestCatalog_FeaturesFixture(t *testing.T) {
	c := load(t, "features")
	if got := codes(c.Diagnostics); !slices.Equal(got, []string{diag.ServerNotNATS, diag.NonJSONContentType}) {
		t.Fatalf("diagnostics = %v", c.Diagnostics)
	}
	orders := c.Services[0]
	if orders.Format != "json" || orders.File != "specs/orders.json" || orders.ID != "urn:example:orders" {
		t.Errorf("IN-05/IN-10 orders = %s %s %s", orders.Format, orders.File, orders.ID)
	}
	if orders.Info.Contact == nil || orders.Info.Contact.Email != "orders@example.com" || orders.Info.License.Name != "Apache-2.0" {
		t.Errorf("IN-20 info = %+v", orders.Info)
	}
	var ids []string
	for _, op := range orders.Operations {
		ids = append(ids, op.ID)
	}
	if !slices.Equal(ids, []string{"askQuote", "exportOrders", "onAudit", "onShipmentUpdated", "ping", "publishMixed", "publishOrderPlaced"}) {
		t.Errorf("IN-24 operation order = %v", ids)
	}

	placed := orders.Operation("publishOrderPlaced")
	if placed.Stream != "ORDERS" || placed.DefaultMode() != ModePublish || !slices.Equal(placed.Modes(), []Mode{ModePublish}) {
		t.Errorf("IN-31 stream op = %+v", placed)
	}
	if m := placed.Messages[0]; m.HeadersPointer != "/components/messages/OrderPlaced/headers" || len(m.Examples) != 2 || m.Examples[1].Name != "express" {
		t.Errorf("message = %+v", m)
	}

	mixed := orders.Operation("publishMixed")
	if len(mixed.Messages) != 2 || mixed.Messages[0].Name != "OrderPlaced" || mixed.Messages[1].Name != "OrderCancelled" {
		t.Errorf("IN-24 message document order = %v", mixed.Messages)
	}
	if ask := orders.Operation("askQuote"); len(ask.Reply.Messages) != 2 || ask.Reply.Messages[0].Name != "Quote" {
		t.Errorf("reply messages = %+v", ask.Reply)
	}

	if exp := orders.Operation("exportOrders"); !exp.IsTarget() || !exp.Disabled() {
		t.Errorf("IN-34 text/csv must be listed but disabled: %+v", exp)
	}
	if shp := orders.Operation("onShipmentUpdated"); shp.Disabled() {
		t.Errorf("IN-34 +json content type must be sendable: %s", shp.DisabledReason)
	}
	if !orders.Servers[0].IsNATS() || orders.Servers[1].IsNATS() {
		t.Errorf("IN-23 servers = %+v", orders.Servers)
	}
}

func TestCatalog_IN35_PatternMatches(t *testing.T) {
	c := load(t, "features")
	e := c.Subject("shipments.eu.updated")
	if !slices.Equal(refs(e.Operations), []string{"shipping.publishShipmentUpdated"}) ||
		!slices.Equal(refs(e.PatternMatches), []string{"orders.onShipmentUpdated"}) {
		t.Errorf("entry = ops %v matches %v", refs(e.Operations), refs(e.PatternMatches))
	}
	if e := c.Subject("orders.placed"); len(e.Operations) != 2 || len(e.PatternMatches) != 0 {
		t.Errorf("orders.placed = %+v", e)
	}
	var addrs []string
	for _, s := range c.Subjects() {
		addrs = append(addrs, s.Address)
	}
	if !slices.IsSorted(addrs) || len(addrs) != 8 {
		t.Errorf("subjects = %v", addrs)
	}
}

func TestCatalog_IN40_IN41_LookupTarget(t *testing.T) {
	c := load(t, "basic-pubsub")
	if op, d := c.LookupTarget("billing.onUserCreated"); d != nil || op.ID != "onUserCreated" {
		t.Errorf("full ref: %v %v", op, d)
	}
	if op, d := c.LookupTarget("onUserCreated"); d != nil || op.Service.Name != "billing" {
		t.Errorf("bare unique id: %v %v", op, d)
	}
	_, d := c.LookupTarget("onUserCreatd")
	if d == nil || d.Code != diag.UnknownRef || !strings.Contains(d.Hint, `"onUserCreated"`) {
		t.Errorf("PG3002 with suggestion: %+v", d)
	}
	if _, d := c.LookupTarget("nope.x"); d == nil || d.Code != diag.UnknownRef {
		t.Errorf("unknown service: %+v", d)
	}
}

func TestCatalog_PG3001_AmbiguousRef(t *testing.T) {
	dir := t.TempDir()
	doc, _ := os.ReadFile(filepath.Join(filepath.Dir(fixture("request-reply")), "docs", "asyncapi", "users.yaml"))
	for _, n := range []string{"a", "b"} {
		_ = os.WriteFile(filepath.Join(dir, n+".yaml"), doc, 0o644)
	}
	_ = os.WriteFile(filepath.Join(dir, "asyncapi-gen.yaml"), []byte("version: 1\nservices:\n  - {name: a, output: a.yaml}\n  - {name: b, output: b.yaml}\n"), 0o644)
	c, _ := LoadProject(project.Options{ConfigPath: filepath.Join(dir, "asyncapi-gen.yaml")})
	_, d := c.LookupTarget("handleGetUser")
	if d == nil || d.Code != diag.AmbiguousRef || !strings.Contains(d.Hint, "a.handleGetUser, b.handleGetUser") {
		t.Fatalf("d = %+v", d)
	}
}

func TestCatalog_PG3002_ReplyChannelOperationIsNotATarget(t *testing.T) {
	c := tempProject(t, "svc.yaml", `asyncapi: 3.0.0
info: {title: t, version: "1"}
channels:
  inbox: {address: null}
operations:
  onInbox: {action: receive, channel: {$ref: '#/channels/inbox'}}
`)
	if _, d := c.LookupTarget("svc.onInbox"); d == nil || d.Code != diag.UnknownRef {
		t.Fatalf("d = %+v", d)
	}
}

func TestCatalog_PG1004_DocumentMissingOthersLoad(t *testing.T) {
	dir := t.TempDir()
	doc, _ := os.ReadFile(filepath.Join(filepath.Dir(fixture("request-reply")), "docs", "asyncapi", "users.yaml"))
	_ = os.MkdirAll(filepath.Join(dir, "docs", "asyncapi"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "docs", "asyncapi", "users.yaml"), doc, 0o644)
	_ = os.WriteFile(filepath.Join(dir, "asyncapi-gen.yaml"), []byte("version: 1\nservices: [{name: billing}, {name: users}]\n"), 0o644)
	c, ds := LoadProject(project.Options{ConfigPath: filepath.Join(dir, "asyncapi-gen.yaml")})
	if got := codes(ds); !slices.Equal(got, []string{diag.DocumentNotFound}) {
		t.Fatalf("codes = %v", got)
	}
	if ds[0].File != "docs/asyncapi/billing.yaml" || ds[0].Hint != `run "asyncapi-gen generate"` {
		t.Errorf("diag = %+v", ds[0])
	}
	if c.Services[0].Loaded || !c.Services[1].Loaded || len(c.Targets()) != 1 {
		t.Errorf("DG-01 users must still load")
	}
}

func TestCatalog_PG2001_AsyncAPIVersion(t *testing.T) {
	for _, doc := range []string{"asyncapi: 2.6.0\ninfo: {title: t, version: '1'}\n", "info: {title: t, version: '1'}\n"} {
		c := tempProject(t, "svc.yaml", doc)
		if got := codes(c.Diagnostics); !slices.Equal(got, []string{diag.AsyncAPIVersion}) || c.Services[0].Loaded {
			t.Errorf("codes = %v", got)
		}
	}
}

func TestCatalog_PG2002_MalformedParts(t *testing.T) {
	tests := map[string]string{
		"yaml syntax": "asyncapi: 3.0.0\ninfo: [\n",
		"no info":     "asyncapi: 3.0.0\n",
		"bad action": `asyncapi: 3.0.0
info: {title: t, version: "1"}
channels: {c: {address: a}}
operations: {op: {action: publish, channel: {$ref: '#/channels/c'}}}
`,
		"broken ref": `asyncapi: 3.0.0
info: {title: t, version: "1"}
channels: {c: {address: a}}
operations: {op: {action: send, channel: {$ref: '#/channels/missing'}}}
`,
		"bad address": `asyncapi: 3.0.0
info: {title: t, version: "1"}
channels: {c: {address: "a..b"}}
`,
		"channels not object": "asyncapi: 3.0.0\ninfo: {title: t, version: '1'}\nchannels: [1]\n",
	}
	for name, doc := range tests {
		t.Run(name, func(t *testing.T) {
			c := tempProject(t, "svc.yaml", doc)
			got := codes(c.Diagnostics)
			if len(got) != 1 || got[0] != diag.DocumentMalformed {
				t.Fatalf("codes = %v (%v)", got, c.Diagnostics)
			}
			if d := c.Diagnostics[0]; d.File != "svc.yaml" || d.Line == 0 {
				t.Errorf("DG-05 diagnostic must be located: %+v", d)
			}
		})
	}
}

func TestCatalog_PG2002_JSONSyntaxLocated(t *testing.T) {
	c := tempProject(t, "svc.json", "{\n  \"asyncapi\": \"3.0.0\",\n  \"info\": }\n")
	if got := codes(c.Diagnostics); !slices.Equal(got, []string{diag.DocumentMalformed}) || c.Diagnostics[0].Line != 3 {
		t.Fatalf("diagnostics = %+v", c.Diagnostics)
	}
}

func TestCatalog_PG2003_ExternalRef(t *testing.T) {
	c := tempProject(t, "svc.yaml", `asyncapi: 3.0.0
info: {title: t, version: "1"}
channels:
  c:
    address: a
    messages:
      M: {$ref: 'other.yaml#/components/messages/M'}
operations:
  op: {action: send, channel: {$ref: '#/channels/c'}}
`)
	if got := codes(c.Diagnostics); !slices.Equal(got, []string{diag.ExternalRef}) {
		t.Fatalf("codes = %v", c.Diagnostics)
	}
	if d := c.Diagnostics[0]; d.Pointer != "/channels/c/messages/M/$ref" || d.Line != 7 {
		t.Errorf("diag = %+v", d)
	}
	if !c.Services[0].Loaded {
		t.Error("the service still loads")
	}
}

func TestCatalog_PG2004_ServerNotNATS(t *testing.T) {
	c := load(t, "features")
	i := slices.IndexFunc(c.Diagnostics, func(d diag.Diagnostic) bool { return d.Code == diag.ServerNotNATS })
	if i < 0 || c.Diagnostics[i].Severity != diag.SeverityWarning || !strings.Contains(c.Diagnostics[i].Message, `"legacy"`) {
		t.Fatalf("diagnostics = %v", c.Diagnostics)
	}
}

func TestCatalog_PG2005_NonJSONContentType(t *testing.T) {
	c := load(t, "features")
	i := slices.IndexFunc(c.Diagnostics, func(d diag.Diagnostic) bool { return d.Code == diag.NonJSONContentType })
	if i < 0 || c.Diagnostics[i].Severity != diag.SeverityWarning || !strings.Contains(c.Diagnostics[i].Message, "exportOrders") {
		t.Fatalf("diagnostics = %v", c.Diagnostics)
	}
}

func TestCatalog_IsJSONContentType(t *testing.T) {
	for ct, want := range map[string]bool{
		"application/json": true, "application/json; charset=utf-8": true, "application/cloudevents+json": true,
		"text/csv": false, "application/xml": false, "+json": false, "": false,
	} {
		if IsJSONContentType(ct) != want {
			t.Errorf("%q: want %v", ct, want)
		}
	}
}
