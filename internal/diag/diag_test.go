package diag

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestDiag_DG03_SortByFileLineColumnCodeFilelessLast(t *testing.T) {
	ds := []Diagnostic{
		{Code: "PG3011", Message: "send 1"},
		{Code: "PG2002", File: "b.yaml", Line: 3},
		{Code: "PG3010", Message: "send 2"},
		{Code: "PG2004", File: "a.yaml", Line: 9},
		{Code: "PG2002", File: "a.yaml", Line: 9},
		{Code: "PG2002", File: "a.yaml", Line: 2, Column: 5},
	}
	Sort(ds)
	var got []string
	for _, d := range ds {
		got = append(got, d.File+"|"+d.Code+"|"+d.Message)
	}
	want := []string{
		"a.yaml|PG2002|", "a.yaml|PG2002|", "a.yaml|PG2004|", "b.yaml|PG2002|",
		"|PG3011|send 1", "|PG3010|send 2",
	}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
	if ds[0].Line != 2 {
		t.Errorf("line 2 should sort before line 9")
	}
}

func TestDiag_TextFormat(t *testing.T) {
	ds := []Diagnostic{
		{Code: DocumentNotFound, Severity: SeverityError, File: "docs/asyncapi/billing.yaml",
			Message: `document for service "billing" not found`, Hint: `run "asyncapi-gen generate"`},
		{Code: PayloadInvalid, Severity: SeverityError, Message: "payload does not match message UserCreated",
			Errors: []PathError{{Path: "/email", Message: "missing property"}}},
		{Code: ServerNotNATS, Severity: SeverityWarning, File: "a.yaml", Line: 4, Column: 3, Message: "w"},
	}
	var buf bytes.Buffer
	if err := WriteText(&buf, ds); err != nil {
		t.Fatal(err)
	}
	want := `docs/asyncapi/billing.yaml: error PG1004: document for service "billing" not found
	hint: run "asyncapi-gen generate"
error PG3011: payload does not match message UserCreated
	at /email: missing property
a.yaml:4:3: warning PG2004: w
3 diagnostics (2 errors, 1 warning)
`
	if buf.String() != want {
		t.Errorf("got:\n%s\nwant:\n%s", buf.String(), want)
	}
}

func TestDiag_JSONFormat(t *testing.T) {
	var buf bytes.Buffer
	_ = WriteJSON(&buf, []Diagnostic{{Code: PayloadInvalid, Severity: SeverityError, Message: "m", Target: "billing.onUserCreated",
		Errors: []PathError{{Path: "/email", Message: "missing property"}}}})
	var got []map[string]any
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got[0]["target"] != "billing.onUserCreated" || got[0]["file"] != nil {
		t.Errorf("got %v", got)
	}
	buf.Reset()
	_ = WriteJSON(&buf, nil)
	if buf.String() != "[]\n" {
		t.Errorf("empty = %q", buf.String())
	}
}

func TestDiag_DefaultSeverity(t *testing.T) {
	for code, want := range map[string]Severity{
		ServerNotNATS: SeverityWarning, NonJSONContentType: SeverityWarning,
		ReplyUnchecked: SeverityWarning, NATSStreamMismatch: SeverityWarning,
		PayloadInvalid: SeverityError, NATSConnect: SeverityError,
	} {
		if got := New(code, "x").Severity; got != want {
			t.Errorf("%s: %s, want %s", code, got, want)
		}
	}
}
