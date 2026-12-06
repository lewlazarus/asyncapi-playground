package subject

import (
	"testing"

	"github.com/lewlazarus/asyncapi-playground/internal/diag"
)

func mustParse(t *testing.T, addr string) Template {
	t.Helper()
	tpl, err := NATS.Parse(addr)
	if err != nil {
		t.Fatalf("Parse(%q): %v", addr, err)
	}
	return tpl
}

func codesOf(ds []diag.Diagnostic) []string {
	var out []string
	for _, d := range ds {
		out = append(out, d.Code)
	}
	return out
}

func TestSubject_Parse(t *testing.T) {
	tpl := mustParse(t, "orders.{orderId}.status")
	if got := tpl.Params(); len(got) != 1 || got[0] != "orderId" {
		t.Errorf("params = %v", got)
	}
	if tpl.HasWildcard() {
		t.Error("no wildcard expected")
	}
	if !mustParse(t, "a.*.c").HasWildcard() || !mustParse(t, "a.>").HasWildcard() {
		t.Error("wildcards expected")
	}
	for _, bad := range []string{"", "a..b", ".a", "a.", "a.>.b", "a.b*", "a.{bad name}", "a b", "a.{x"} {
		if _, err := NATS.Parse(bad); err == nil {
			t.Errorf("Parse(%q): want error", bad)
		}
	}
}

func TestSubject_Resolve(t *testing.T) {
	tests := []struct {
		name     string
		addr     string
		params   map[string]string
		concrete string
		want     string
		codes    []string
	}{
		{"literal", "users.created", nil, "", "users.created", nil},
		{"MSG01 param", "orders.{orderId}.status", map[string]string{"orderId": "o_42"}, "", "orders.o_42.status", nil},
		{"MSG01 PG3003 missing param", "orders.{orderId}.status", nil, "", "", []string{diag.MissingParam}},
		{"MSG01 PG3005 unknown param", "orders.{orderId}.status", map[string]string{"orderId": "x", "nope": "y"}, "", "", []string{diag.UnknownParam}},
		{"MSG02 PG3004 dot", "orders.{orderId}.status", map[string]string{"orderId": "a.b"}, "", "", []string{diag.BadParamValue}},
		{"MSG02 PG3004 space", "orders.{orderId}.status", map[string]string{"orderId": "a b"}, "", "", []string{diag.BadParamValue}},
		{"MSG02 PG3004 star", "orders.{orderId}.status", map[string]string{"orderId": "*"}, "", "", []string{diag.BadParamValue}},
		{"MSG02 PG3004 gt", "orders.{orderId}.status", map[string]string{"orderId": ">"}, "", "", []string{diag.BadParamValue}},
		{"MSG02 PG3004 empty", "orders.{orderId}.status", map[string]string{"orderId": ""}, "", "", []string{diag.BadParamValue}},
		{"MSG03 star", "shipments.*.updated", nil, "shipments.eu.updated", "shipments.eu.updated", nil},
		{"MSG03 tail", "audit.>", nil, "audit.a.b", "audit.a.b", nil},
		{"MSG03 PG3006 missing subject", "audit.>", nil, "", "", []string{diag.SubjectMismatch}},
		{"MSG03 PG3006 no match", "shipments.*.updated", nil, "shipments.eu.created", "", []string{diag.SubjectMismatch}},
		{"MSG03 PG3006 tail needs a token", "audit.>", nil, "audit", "", []string{diag.SubjectMismatch}},
		{"MSG03 PG3006 wildcard in subject", "audit.>", nil, "audit.*", "", []string{diag.SubjectMismatch}},
		{"MSG03 PG3006 empty token", "audit.>", nil, "audit..x", "", []string{diag.SubjectMismatch}},
		{"MSG04 PG3007 subject on literal", "users.created", nil, "users.created", "", []string{diag.SubjectNotAllowed}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ds := Resolve(NATS, mustParse(t, tt.addr), tt.params, tt.concrete)
			gotCodes := codesOf(ds)
			if len(gotCodes) != len(tt.codes) {
				t.Fatalf("codes = %v, want %v (%v)", gotCodes, tt.codes, ds)
			}
			for i := range tt.codes {
				if gotCodes[i] != tt.codes[i] {
					t.Fatalf("codes = %v, want %v", gotCodes, tt.codes)
				}
			}
			if got != tt.want {
				t.Errorf("subject = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSubject_MSG05_ResolvedSubjectIsConcrete(t *testing.T) {
	got, ds := Resolve(NATS, mustParse(t, "x.{p}.y.{q}"), map[string]string{"p": "1", "q": "2"}, "")
	if len(ds) != 0 || got != "x.1.y.2" {
		t.Fatalf("got %q, %v", got, ds)
	}
	for _, tok := range NATS.Split(got) {
		if !NATS.ValidToken(tok) {
			t.Errorf("token %q is not concrete", tok)
		}
	}
}

func TestSubject_IN35_Overlaps(t *testing.T) {
	tests := []struct {
		pattern, addr string
		want          bool
	}{
		{"users.>", "users.created", true},
		{"users.>", "users", false},
		{"users.*", "users.created", true},
		{"users.*", "users.a.b", false},
		{"*.created", "users.created", true},
		{"orders.*.status", "orders.{orderId}.status", true},
		{"orders.{id}.status", "orders.o1.status", true},
		{"orders.*.status", "orders.o1.state", false},
		{"users.>", "users.*", false},
	}
	for _, tt := range tests {
		if got := Overlaps(mustParse(t, tt.pattern), mustParse(t, tt.addr)); got != tt.want {
			t.Errorf("Overlaps(%s, %s) = %v, want %v", tt.pattern, tt.addr, got, tt.want)
		}
	}
}
