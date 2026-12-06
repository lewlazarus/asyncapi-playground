package docnode

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestParseYAML_KeepsOrderAndPositions(t *testing.T) {
	n, err := ParseYAML([]byte("b: 1\na:\n  - x\n  - 2.5\nc: null\nd: true\ne: \"2026\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := string(n.JSON()); got != `{"b":1,"a":["x",2.5],"c":null,"d":true,"e":"2026"}` {
		t.Fatalf("JSON = %s", got)
	}
	if a := n.Get("a"); a.Line != 3 {
		t.Errorf("a line = %d, want 3", a.Line)
	}
}

func TestParseYAML_SyntaxErrorHasLine(t *testing.T) {
	_, err := ParseYAML([]byte("a: 1\nb: [\n"))
	se, ok := err.(*SyntaxError)
	if !ok || se.Line == 0 {
		t.Fatalf("err = %#v, want SyntaxError with line", err)
	}
}

func TestParseYAML_DuplicateKey(t *testing.T) {
	if _, err := ParseYAML([]byte("a: 1\na: 2\n")); err == nil {
		t.Fatal("want error")
	}
}

func TestParseJSON_OrderPositionsAndErrors(t *testing.T) {
	n, err := ParseJSON([]byte("{\n  \"z\": {\"k\": [1, \"s\"]},\n  \"a\": false\n}"))
	if err != nil {
		t.Fatal(err)
	}
	if got := string(n.JSON()); got != `{"z":{"k":[1,"s"]},"a":false}` {
		t.Fatalf("JSON = %s", got)
	}
	if z := n.Get("z"); z.Line != 2 || z.Column != 8 {
		t.Errorf("z at %d:%d, want 2:8", z.Line, z.Column)
	}
	for _, bad := range []string{`{"a":}`, `{"a":1} x`, `[1,2`, ``} {
		if _, err := ParseJSON([]byte(bad)); err == nil {
			t.Errorf("ParseJSON(%q): want error", bad)
		}
	}
}

func TestLookupAndPointer(t *testing.T) {
	n, _ := ParseJSON([]byte(`{"a/b":{"c~d":[10,20]}}`))
	ptr := Pointer("a/b", "c~d") + "/1"
	if got := n.Lookup(ptr); got == nil || got.Scalar != "20" {
		t.Fatalf("Lookup(%s) = %v", ptr, got)
	}
	if n.Lookup("/missing/x") != nil || n.Lookup("nope") != nil {
		t.Error("want nil for missing pointers")
	}
}

func TestToAnyAndEqual(t *testing.T) {
	a, _ := ParseJSON([]byte(`{"x":1,"y":[true,null]}`))
	b, _ := ParseYAML([]byte("y: [true, null]\nx: 1.0\n"))
	if !Equal(a, b) {
		t.Error("want equal")
	}
	m := a.ToAny().(map[string]any)
	if m["x"] != json.Number("1") {
		t.Errorf("x = %#v", m["x"])
	}
}

func TestYAMLRoundTrip(t *testing.T) {
	n, _ := ParseJSON([]byte(`{"b":"multi\nline","a":[1,{"k":null}]}`))
	back, err := ParseYAML(n.YAML())
	if err != nil {
		t.Fatal(err)
	}
	if !Equal(n, back) {
		t.Fatalf("round trip differs:\n%s", n.YAML())
	}
	if !strings.HasPrefix(string(n.YAML()), "b: |-") {
		t.Errorf("want literal block first:\n%s", n.YAML())
	}
}

func TestJSONDoesNotEscapeHTML(t *testing.T) {
	if got := string(NewString("<a&b>").JSON()); got != `"<a&b>"` {
		t.Errorf("got %s", got)
	}
}
