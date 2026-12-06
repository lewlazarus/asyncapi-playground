// Package payload validates payloads, headers and replies against message
// schemas, and produces examples, skeletons and display trees of schemas.
package payload

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/lewlazarus/asyncapi-playground/internal/catalog"
	"github.com/lewlazarus/asyncapi-playground/internal/diag"
	"github.com/lewlazarus/asyncapi-playground/internal/docnode"
)

// Validator compiles message schemas on first use and caches them. It is safe
// for concurrent use. Build a new Validator for a new catalog.
type Validator struct {
	mu       sync.Mutex
	services map[*catalog.Service]*serviceSchemas
}

type serviceSchemas struct {
	url      string
	compiler *jsonschema.Compiler
	compiled map[string]*jsonschema.Schema
	err      error
}

// NewValidator returns an empty validator.
func NewValidator() *Validator {
	return &Validator{services: map[*catalog.Service]*serviceSchemas{}}
}

func (v *Validator) schema(svc *catalog.Service, ptr string) (*jsonschema.Schema, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	ss := v.services[svc]
	if ss == nil {
		ss = &serviceSchemas{
			url:      "mem://documents/" + url.PathEscape(svc.Name) + ".json",
			compiler: jsonschema.NewCompiler(),
			compiled: map[string]*jsonschema.Schema{},
		}
		ss.compiler.DefaultDraft(jsonschema.Draft7)
		// format is an annotation, not an assertion: replace every format the
		// document names with one that accepts anything.
		for _, name := range formatNames(svc.Doc) {
			ss.compiler.RegisterFormat(&jsonschema.Format{Name: name, Validate: func(any) error { return nil }})
		}
		ss.err = ss.compiler.AddResource(ss.url, svc.Doc.ToAny())
		v.services[svc] = ss
	}
	if ss.err != nil {
		return nil, ss.err
	}
	if s := ss.compiled[ptr]; s != nil {
		return s, nil
	}
	s, err := ss.compiler.Compile(ss.url + "#" + ptr)
	if err != nil {
		return nil, err
	}
	ss.compiled[ptr] = s
	return s, nil
}

func formatNames(doc *docnode.Node) []string {
	var names []string
	doc.Walk(func(_ string, n *docnode.Node) {
		if f, ok := n.Get("format").Str(); ok && !slices.Contains(names, f) {
			names = append(names, f)
		}
	})
	return names
}

// Check validates instance against the schema at ptr in the service's
// document. It returns nil when the instance is valid.
func (v *Validator) Check(svc *catalog.Service, ptr string, instance *docnode.Node) ([]diag.PathError, error) {
	s, err := v.schema(svc, ptr)
	if err != nil {
		return nil, fmt.Errorf("compile schema %s: %w", ptr, err)
	}
	err = s.Validate(instance.ToAny())
	if err == nil {
		return nil, nil
	}
	ve, ok := err.(*jsonschema.ValidationError)
	if !ok {
		return []diag.PathError{{Path: "", Message: err.Error()}}, nil
	}
	return leafErrors(ve), nil
}

// leafErrors keeps the most specific errors: the leaves of the error tree.
func leafErrors(ve *jsonschema.ValidationError) []diag.PathError {
	var out []diag.PathError
	var walk func(u jsonschema.OutputUnit)
	walk = func(u jsonschema.OutputUnit) {
		if len(u.Errors) == 0 {
			if u.Error != nil {
				pe := diag.PathError{Path: u.InstanceLocation, Message: u.Error.String()}
				if !slices.Contains(out, pe) {
					out = append(out, pe)
				}
			}
			return
		}
		for _, c := range u.Errors {
			walk(c)
		}
	}
	walk(*ve.DetailedOutput())
	slices.SortStableFunc(out, func(a, b diag.PathError) int { return strings.Compare(a.Path, b.Path) })
	return out
}

// HeadersObject turns NATS headers into the JSON object the headers schema
// describes: one value becomes a string, several become an array of strings.
func HeadersObject(h map[string][]string) *docnode.Node {
	obj := docnode.NewObject()
	keys := make([]string, 0, len(h))
	for k := range h {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		vals := h[k]
		if len(vals) == 1 {
			obj.Set(k, docnode.NewString(vals[0]))
			continue
		}
		arr := docnode.NewArray()
		arr.Items = []*docnode.Node{}
		for _, v := range vals {
			arr.Items = append(arr.Items, docnode.NewString(v))
		}
		obj.Set(k, arr)
	}
	return obj
}

// ParseJSON parses payload text. The error is a diag.PayloadNotJSON diagnostic.
func ParseJSON(text string) (*docnode.Node, *diag.Diagnostic) {
	n, err := docnode.ParseJSON([]byte(text))
	if err != nil {
		d := diag.New(diag.PayloadNotJSON, "payload is not valid JSON: %v", err)
		return nil, &d
	}
	return n, nil
}

// ReplyMatch is the result of checking a reply against reply messages.
type ReplyMatch struct {
	// Message is the first reply message the reply validates against.
	Message *catalog.Message
	// Errors holds, when nothing matched, the errors per reply message.
	Errors []diag.PathError
}

// MatchReply checks a reply body (and headers) against each reply message in
// document order; the first one that validates is the match.
func (v *Validator) MatchReply(msgs []*catalog.Message, body []byte, headers map[string][]string) (ReplyMatch, error) {
	n, err := docnode.ParseJSON(body)
	if err != nil {
		return ReplyMatch{Errors: []diag.PathError{{Path: "", Message: "reply is not valid JSON: " + err.Error()}}}, nil
	}
	var all []diag.PathError
	for _, m := range msgs {
		errs, err := v.CheckMessage(m, n, headers)
		if err != nil {
			return ReplyMatch{}, err
		}
		if len(errs) == 0 {
			return ReplyMatch{Message: m}, nil
		}
		for _, e := range errs {
			e.ReplyMessage = m.Name
			all = append(all, e)
		}
	}
	return ReplyMatch{Errors: all}, nil
}

// CheckMessage validates a payload and headers against a message. Header
// errors have paths prefixed with "headers:" to tell them apart.
func (v *Validator) CheckMessage(m *catalog.Message, payload *docnode.Node, headers map[string][]string) ([]diag.PathError, error) {
	var out []diag.PathError
	if m.PayloadPointer != "" {
		errs, err := v.Check(m.Service, m.PayloadPointer, payload)
		if err != nil {
			return nil, err
		}
		out = append(out, errs...)
	}
	if m.HeadersPointer != "" {
		errs, err := v.Check(m.Service, m.HeadersPointer, HeadersObject(headers))
		if err != nil {
			return nil, err
		}
		for _, e := range errs {
			e.Path = "headers:" + e.Path
			out = append(out, e)
		}
	}
	return out, nil
}
