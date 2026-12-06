// Package diag defines diagnostics: coded, located messages that loading and
// sending collect and report together.
package diag

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
)

// Severity of a diagnostic.
type Severity string

const (
	SeverityError   Severity = "error"
	SeverityWarning Severity = "warning"
)

// Diagnostic codes. Codes are stable and never reused.
const (
	ConfigNotFound      = "PG1001"
	ConfigInvalid       = "PG1002"
	ConfigVersion       = "PG1003"
	DocumentNotFound    = "PG1004"
	UnknownService      = "PG1005"
	AsyncAPIVersion     = "PG2001"
	DocumentMalformed   = "PG2002"
	ExternalRef         = "PG2003"
	ServerNotNATS       = "PG2004"
	NonJSONContentType  = "PG2005"
	AmbiguousRef        = "PG3001"
	UnknownRef          = "PG3002"
	MissingParam        = "PG3003"
	BadParamValue       = "PG3004"
	UnknownParam        = "PG3005"
	SubjectMismatch     = "PG3006"
	SubjectNotAllowed   = "PG3007"
	NoServer            = "PG3009"
	PayloadNotJSON      = "PG3010"
	PayloadInvalid      = "PG3011"
	ReplyInvalid        = "PG3012"
	HeadersInvalid      = "PG3013"
	ReplyUnchecked      = "PG3014"
	MessageNotChosen    = "PG3015"
	RequestOnStream     = "PG3016"
	NATSConnect         = "PG4001"
	NATSNoResponders    = "PG4002"
	NATSTimeout         = "PG4003"
	NATSNoStream        = "PG4004"
	NATSStreamMismatch  = "PG4005"
	NATSPublishRejected = "PG4006"
)

var warnings = map[string]bool{
	ServerNotNATS:      true,
	NonJSONContentType: true,
	ReplyUnchecked:     true,
	NATSStreamMismatch: true,
}

// DefaultSeverity returns the severity a code has unless downgraded.
func DefaultSeverity(code string) Severity {
	if warnings[code] {
		return SeverityWarning
	}
	return SeverityError
}

// PathError is one validation failure at a JSON pointer inside a payload,
// headers object, or reply.
type PathError struct {
	Path    string `json:"path"`
	Message string `json:"message"`
	// Message names the reply message this error was checked against, for
	// reply errors only.
	ReplyMessage string `json:"replyMessage,omitempty"`
}

// Diagnostic is one problem found while loading or sending.
type Diagnostic struct {
	Code     string      `json:"code"`
	Severity Severity    `json:"severity"`
	Message  string      `json:"message"`
	File     string      `json:"file,omitempty"`
	Line     int         `json:"line,omitempty"`
	Column   int         `json:"column,omitempty"`
	Pointer  string      `json:"pointer,omitempty"`
	Service  string      `json:"service,omitempty"`
	Target   string      `json:"target,omitempty"`
	Hint     string      `json:"hint,omitempty"`
	Errors   []PathError `json:"errors,omitempty"`
}

// New returns a diagnostic with the code's default severity.
func New(code, format string, args ...any) Diagnostic {
	return Diagnostic{Code: code, Severity: DefaultSeverity(code), Message: fmt.Sprintf(format, args...)}
}

// IsError reports whether the diagnostic has error severity.
func (d Diagnostic) IsError() bool { return d.Severity == SeverityError }

// Error is a diagnostic carried as a Go error.
type Error struct{ Diagnostic Diagnostic }

func (e *Error) Error() string { return e.Diagnostic.Code + ": " + e.Diagnostic.Message }

// AsError wraps d as an error.
func AsError(d Diagnostic) error { return &Error{Diagnostic: d} }

// HasErrors reports whether any diagnostic has error severity.
func HasErrors(ds []Diagnostic) bool {
	return slices.ContainsFunc(ds, Diagnostic.IsError)
}

// Sort orders diagnostics by file, line, column and code. Diagnostics without
// a file keep their relative order and come last.
func Sort(ds []Diagnostic) {
	slices.SortStableFunc(ds, func(a, b Diagnostic) int {
		switch {
		case a.File == "" && b.File == "":
			return 0
		case a.File == "":
			return 1
		case b.File == "":
			return -1
		}
		return cmp.Or(
			cmp.Compare(a.File, b.File),
			cmp.Compare(a.Line, b.Line),
			cmp.Compare(a.Column, b.Column),
			cmp.Compare(a.Code, b.Code),
		)
	})
}

// WriteText prints diagnostics in the human-readable format, followed by a
// count line. Nothing is printed for an empty list.
func WriteText(w io.Writer, ds []Diagnostic) error {
	if len(ds) == 0 {
		return nil
	}
	var b strings.Builder
	var errs, warns int
	for _, d := range ds {
		if d.IsError() {
			errs++
		} else {
			warns++
		}
		if d.File != "" {
			b.WriteString(d.File)
			if d.Line > 0 {
				fmt.Fprintf(&b, ":%d", d.Line)
				if d.Column > 0 {
					fmt.Fprintf(&b, ":%d", d.Column)
				}
			}
			b.WriteString(": ")
		}
		fmt.Fprintf(&b, "%s %s: %s\n", d.Severity, d.Code, d.Message)
		if d.Pointer != "" {
			fmt.Fprintf(&b, "\tat %s\n", d.Pointer)
		}
		for _, e := range d.Errors {
			path := e.Path
			if path == "" {
				path = "(root)"
			}
			if e.ReplyMessage != "" {
				fmt.Fprintf(&b, "\t%s at %s: %s\n", e.ReplyMessage, path, e.Message)
			} else {
				fmt.Fprintf(&b, "\tat %s: %s\n", path, e.Message)
			}
		}
		if d.Hint != "" {
			fmt.Fprintf(&b, "\thint: %s\n", d.Hint)
		}
	}
	fmt.Fprintf(&b, "%d %s (%s)\n", len(ds), plural(len(ds), "diagnostic"), counts(errs, warns))
	_, err := io.WriteString(w, b.String())
	return err
}

func counts(errs, warns int) string {
	var parts []string
	if errs > 0 {
		parts = append(parts, fmt.Sprintf("%d %s", errs, plural(errs, "error")))
	}
	if warns > 0 {
		parts = append(parts, fmt.Sprintf("%d %s", warns, plural(warns, "warning")))
	}
	return strings.Join(parts, ", ")
}

func plural(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}

// WriteJSON prints diagnostics as an indented JSON array.
func WriteJSON(w io.Writer, ds []Diagnostic) error {
	if ds == nil {
		ds = []Diagnostic{}
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(ds)
}
