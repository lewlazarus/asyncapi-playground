package payload

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/lewlazarus/asyncapi-playground/internal/catalog"
	"github.com/lewlazarus/asyncapi-playground/internal/diag"
	"github.com/lewlazarus/asyncapi-playground/internal/docnode"
	"github.com/lewlazarus/asyncapi-playground/internal/project"
)

func features(t *testing.T) *catalog.Catalog {
	t.Helper()
	cfg, _ := filepath.Abs(filepath.Join("..", "..", "testdata", "projects", "features", "asyncapi-gen.yaml"))
	c, ds := catalog.LoadProject(project.Options{ConfigPath: cfg})
	if c == nil {
		t.Fatal(ds)
	}
	return c
}

func mustJSON(t *testing.T, s string) *docnode.Node {
	t.Helper()
	n, err := docnode.ParseJSON([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func paths(errs []diag.PathError) []string {
	var out []string
	for _, e := range errs {
		out = append(out, e.Path)
	}
	return out
}

func TestPayload_MSG12_PG3010_NotJSON(t *testing.T) {
	for _, s := range []string{"", "{", `{"a":1}x`, "nope"} {
		if _, d := ParseJSON(s); d == nil || d.Code != diag.PayloadNotJSON {
			t.Errorf("ParseJSON(%q) = %v", s, d)
		}
	}
	if n, d := ParseJSON(` {"a": [1]} `); d != nil || string(n.JSON()) != `{"a":[1]}` {
		t.Errorf("valid JSON rejected: %v", d)
	}
}

func TestPayload_MSG13_ValidatesWithRefsAndInstancePaths(t *testing.T) {
	c := features(t)
	m := c.Service("orders").Message("OrderPlaced")
	v := NewValidator()

	errs, err := v.Check(m.Service, m.PayloadPointer, mustJSON(t, string(m.Examples[0].Payload.JSON())))
	if err != nil || len(errs) != 0 {
		t.Fatalf("example must validate: %v %v", errs, err)
	}

	errs, err = v.Check(m.Service, m.PayloadPointer, mustJSON(t,
		`{"order_id":5,"total":{"amount":0},"items":[{"sku":"a"}],"channel":"x"}`))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"/channel", "/items/0", "/order_id", "/total", "/total/amount"}
	if got := paths(errs); !slices.Equal(got, want) {
		t.Errorf("paths = %v, want %v (%v)", got, want, errs)
	}
	for _, e := range errs {
		if strings.Contains(e.Message, "validation failed") || strings.Contains(e.Message, "'allOf' failed") {
			t.Errorf("wrapper error kept: %v", e)
		}
	}
}

func TestPayload_MSG13_FormatIsAnnotationOnly(t *testing.T) {
	c := features(t)
	m := c.Service("orders").Message("OrderPlaced")
	errs, err := NewValidator().Check(m.Service, m.PayloadPointer, mustJSON(t,
		`{"order_id":"not-a-uuid","total":{"amount":1,"currency":"EUR"},"items":[],"contact":"nope","site":"::","placed_at":"yesterday","day":"x"}`))
	if err != nil || len(errs) != 0 {
		t.Fatalf("format must not be asserted: %v %v", errs, err)
	}
}

func TestPayload_MSG21_HeadersObject(t *testing.T) {
	got := HeadersObject(map[string][]string{"X-Trace": {"abc"}, "X-Tags": {"a", "b"}})
	if s := string(got.JSON()); s != `{"X-Tags":["a","b"],"X-Trace":"abc"}` {
		t.Errorf("headers = %s", s)
	}
}

func TestPayload_MSG21_HeadersValidated(t *testing.T) {
	c := features(t)
	m := c.Service("orders").Message("OrderPlaced")
	payload := m.Examples[0].Payload
	v := NewValidator()
	errs, err := v.CheckMessage(m, payload, map[string][]string{"X-Trace": {"t1"}, "X-Tags": {"a", "b"}})
	if err != nil || len(errs) != 0 {
		t.Fatalf("valid headers rejected: %v %v", errs, err)
	}
	errs, _ = v.CheckMessage(m, payload, map[string][]string{"X-Tags": {"a"}})
	if got := paths(errs); !slices.Equal(got, []string{"headers:", "headers:/X-Tags"}) {
		t.Errorf("paths = %v (%v)", got, errs)
	}
}

func TestPayload_MSG11a_MatchReplyFirstValidInDocumentOrder(t *testing.T) {
	c := features(t)
	op := c.Service("orders").Operation("askQuote")
	v := NewValidator()
	r, err := v.MatchReply(op.Reply.Messages, []byte(`{"price": 10}`), nil)
	if err != nil || r.Message == nil || r.Message.Name != "Quote" {
		t.Fatalf("match = %+v %v", r, err)
	}
	r, _ = v.MatchReply(op.Reply.Messages, []byte(`{"error": "no stock"}`), nil)
	if r.Message == nil || r.Message.Name != "QuoteError" {
		t.Fatalf("match = %+v", r)
	}
	r, _ = v.MatchReply(op.Reply.Messages, []byte(`{"other": true}`), nil)
	if r.Message != nil || len(r.Errors) == 0 {
		t.Fatalf("want no match: %+v", r)
	}
	var names []string
	for _, e := range r.Errors {
		if !slices.Contains(names, e.ReplyMessage) {
			names = append(names, e.ReplyMessage)
		}
	}
	if !slices.Equal(names, []string{"Quote", "QuoteError"}) {
		t.Errorf("errors per reply message = %v", r.Errors)
	}
	r, _ = v.MatchReply(op.Reply.Messages, []byte(`not json`), nil)
	if r.Message != nil || len(r.Errors) != 1 || !strings.Contains(r.Errors[0].Message, "not valid JSON") {
		t.Errorf("non-JSON reply: %+v", r)
	}
}

func TestPayload_MSG31_Skeleton(t *testing.T) {
	c := features(t)
	orders := c.Service("orders")
	tests := map[string]string{
		"/components/messages/OrderPlaced/payload": `{"order_id":"00000000-0000-0000-0000-000000000000",` +
			`"total":{"amount":1,"currency":"EUR"},"ship_to":{"city":"","zip":""},"items":[{"sku":"","qty":1}],` +
			`"express":false,"labels":{},"placed_at":"2026-01-02T15:04:05Z","contact":"user@example.com",` +
			`"site":"https://example.com","day":"2026-01-02","channel":"web","note":"","weight":0}`,
		"/components/messages/OrderCancelled/payload":  `{"order_id":"","reason":""}`,
		"/components/messages/QuoteRequest/payload":    `{"sku":"sku-1"}`,
		"/components/messages/ShipmentUpdated/payload": `{"shipment_id":"","state":"updated"}`,
		"/components/messages/Ping/payload":            `{}`,
		"/components/messages/OrderExport/payload":     `""`,
	}
	for ptr, want := range tests {
		got := string(Skeleton(orders.Doc, ptr).JSON())
		if got != want {
			t.Errorf("%s:\n got %s\nwant %s", ptr, got, want)
		}
		for range 5 {
			if again := string(Skeleton(orders.Doc, ptr).JSON()); again != got {
				t.Fatalf("%s: skeleton is not deterministic", ptr)
			}
		}
	}
}

func TestPayload_MSG31_SkeletonRules(t *testing.T) {
	doc := mustJSON(t, `{"s":{
		"deep":{"$ref":"#/s/deep"},
		"nullable":{"type":["null","integer"],"minimum":3},
		"anyNull":{"anyOf":[{"type":"null"}]},
		"unknown":{"not":{}},
		"tuple":{"type":"array","items":[{"type":"boolean"}]},
		"defaultWins":{"type":"string","default":"d","examples":["e"],"enum":["x"]},
		"examplesBeforeEnum":{"examples":["e"],"enum":["x"]},
		"enumBeforeConst":{"enum":["x"],"const":"c"}
	}}`)
	for ptr, want := range map[string]string{
		"/s/deep":               "null",
		"/s/nullable":           "3",
		"/s/anyNull":            "null",
		"/s/unknown":            "null",
		"/s/tuple":              "[false]",
		"/s/defaultWins":        `"d"`,
		"/s/examplesBeforeEnum": `"e"`,
		"/s/enumBeforeConst":    `"x"`,
	} {
		if got := string(Skeleton(doc, ptr).JSON()); got != want {
			t.Errorf("%s = %s, want %s", ptr, got, want)
		}
	}
}

func TestPayload_MSG32_SkeletonMayFailValidation(t *testing.T) {
	c := features(t)
	m := c.Service("orders").Message("OrderPlaced")
	errs, err := NewValidator().Check(m.Service, m.PayloadPointer, Skeleton(m.Service.Doc, m.PayloadPointer))
	if err != nil {
		t.Fatal(err)
	}
	if got := paths(errs); !slices.Equal(got, []string{"/ship_to/zip"}) {
		t.Errorf("errors = %v; the zip pattern should fail on the skeleton", errs)
	}
}

func TestPayload_SchemaTree(t *testing.T) {
	c := features(t)
	orders := c.Service("orders")
	tr := SchemaTree(orders.Doc, "/components/messages/OrderPlaced/payload")
	if tr.Ref != "OrderPlaced" || tr.GoType != "example.com/orders.OrderPlaced" || len(tr.Properties) != 13 {
		t.Fatalf("tree = %+v", tr)
	}
	byName := map[string]TreeProperty{}
	for _, p := range tr.Properties {
		byName[p.Name] = p
	}
	if total := byName["total"]; !total.Required || total.Schema.Ref != "Money" || total.Schema.Description != "Order total." {
		t.Errorf("allOf-wrapped ref = %+v", total.Schema)
	}
	if note := byName["note"].Schema; !note.Nullable || !slices.Equal(note.Type, []string{"string"}) {
		t.Errorf("oneOf null = %+v", note)
	}
	if labels := byName["labels"].Schema; labels.AdditionalProperties == nil || labels.AdditionalProperties.Type[0] != "string" {
		t.Errorf("map = %+v", labels)
	}
	if zip := byName["ship_to"].Schema.Properties[1].Schema; string(zip.Constraints["pattern"]) != `"^[0-9]{5}$"` {
		t.Errorf("constraints = %+v", zip.Constraints)
	}
	if ch := byName["channel"].Schema; len(ch.Enum) != 2 {
		t.Errorf("enum = %+v", ch)
	}
	reason := SchemaTree(orders.Doc, "/components/schemas/OrderCancelled").Properties[1]
	if !reason.Required || !reason.Schema.Nullable {
		t.Errorf("type list with null = %+v", reason)
	}
	if qe := SchemaTree(orders.Doc, "/components/schemas/QuoteError"); !qe.Closed {
		t.Errorf("closed = %+v", qe)
	}
	rec := SchemaTree(mustJSON(t, `{"a":{"type":"object","properties":{"self":{"$ref":"#/a"}}}}`), "/a")
	if !rec.Properties[0].Schema.Properties[0].Schema.Recursive {
		t.Errorf("recursive refs must be cut")
	}
}
