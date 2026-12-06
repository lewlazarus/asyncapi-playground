// Package subject parses channel address templates, fills in parameters, and
// matches subjects against wildcard addresses. Broker-specific token rules sit
// behind Protocol so another broker can be added.
package subject

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/lewlazarus/asyncapi-playground/internal/diag"
)

// TokenKind classifies one token of an address template.
type TokenKind int

const (
	Literal TokenKind = iota
	Param             // {name}: exactly one token
	Single            // matches exactly one token
	Tail              // matches one or more trailing tokens
)

// Token is one part of an address template.
type Token struct {
	Kind TokenKind
	// Text is the literal text, or the parameter name for Param.
	Text string
}

// Template is a parsed channel address.
type Template struct {
	Address string
	Tokens  []Token
}

// Protocol holds the token rules of a broker.
type Protocol interface {
	// Parse splits an address into tokens and checks its syntax.
	Parse(address string) (Template, error)
	// ValidToken reports whether s can stand as one concrete token.
	ValidToken(s string) bool
	// Join builds a subject from concrete tokens.
	Join(tokens []string) string
	// Split splits a concrete subject into tokens.
	Split(subject string) []string
}

// NATS is the token rule set of NATS subjects.
var NATS Protocol = natsProtocol{}

type natsProtocol struct{}

var paramName = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

func (natsProtocol) Split(s string) []string     { return strings.Split(s, ".") }
func (natsProtocol) Join(tokens []string) string { return strings.Join(tokens, ".") }

func (natsProtocol) ValidToken(s string) bool {
	return s != "" && s != "*" && s != ">" && !strings.ContainsAny(s, ". \t\r\n\f\v") &&
		!strings.ContainsFunc(s, isSpace)
}

func isSpace(r rune) bool {
	switch r {
	case ' ', '\t', '\n', '\r', '\f', '\v', 0x85, 0xA0:
		return true
	}
	return false
}

func (p natsProtocol) Parse(address string) (Template, error) {
	t := Template{Address: address}
	if address == "" {
		return t, fmt.Errorf("empty address")
	}
	parts := p.Split(address)
	for i, part := range parts {
		switch {
		case part == "":
			return t, fmt.Errorf("address %q has an empty token", address)
		case part == "*":
			t.Tokens = append(t.Tokens, Token{Kind: Single, Text: part})
		case part == ">":
			if i != len(parts)-1 {
				return t, fmt.Errorf("address %q: > must be the last token", address)
			}
			t.Tokens = append(t.Tokens, Token{Kind: Tail, Text: part})
		case strings.HasPrefix(part, "{") && strings.HasSuffix(part, "}"):
			name := part[1 : len(part)-1]
			if !paramName.MatchString(name) {
				return t, fmt.Errorf("address %q: invalid parameter %q", address, part)
			}
			t.Tokens = append(t.Tokens, Token{Kind: Param, Text: name})
		case strings.ContainsAny(part, "{}*>") || !p.ValidToken(part):
			return t, fmt.Errorf("address %q: invalid token %q", address, part)
		default:
			t.Tokens = append(t.Tokens, Token{Kind: Literal, Text: part})
		}
	}
	return t, nil
}

// Params returns the parameter names in address order.
func (t Template) Params() []string {
	var out []string
	for _, tok := range t.Tokens {
		if tok.Kind == Param && !slices.Contains(out, tok.Text) {
			out = append(out, tok.Text)
		}
	}
	return out
}

// HasWildcard reports whether the address contains a wildcard token.
func (t Template) HasWildcard() bool {
	return slices.ContainsFunc(t.Tokens, func(tok Token) bool { return tok.Kind == Single || tok.Kind == Tail })
}

// Resolve builds the concrete subject. Without wildcards the subject comes
// from the address and params; concrete must be empty. With wildcards,
// concrete is required and must match the address.
func Resolve(p Protocol, t Template, params map[string]string, concrete string) (string, []diag.Diagnostic) {
	var ds []diag.Diagnostic
	names := t.Params()
	for _, k := range slices.Sorted(maps.Keys(params)) {
		if !slices.Contains(names, k) {
			d := diag.New(diag.UnknownParam, "parameter %q is not in address %s", k, t.Address)
			if len(names) > 0 {
				d.Hint = "parameters: " + strings.Join(names, ", ")
			}
			ds = append(ds, d)
		}
	}

	if t.HasWildcard() {
		switch {
		case concrete == "":
			ds = append(ds, diag.New(diag.SubjectMismatch, "address %s has wildcards; give a concrete subject that matches it", t.Address))
		case !concreteSubject(p, concrete):
			ds = append(ds, diag.New(diag.SubjectMismatch, "subject %q must be a concrete subject without wildcards", concrete))
		case !Match(p, t, concrete, params):
			ds = append(ds, diag.New(diag.SubjectMismatch, "subject %q does not match address %s", concrete, t.Address))
		}
		if len(ds) > 0 {
			return "", ds
		}
		return concrete, nil
	}
	if concrete != "" {
		ds = append(ds, diag.New(diag.SubjectNotAllowed, "a subject can only be given for wildcard addresses; %s is built from its address", t.Address))
	}

	out := make([]string, len(t.Tokens))
	for i, tok := range t.Tokens {
		if tok.Kind == Literal {
			out[i] = tok.Text
			continue
		}
		v, ok := params[tok.Text]
		switch {
		case !ok:
			ds = append(ds, diag.New(diag.MissingParam, "missing value for parameter %q of address %s", tok.Text, t.Address))
		case !p.ValidToken(v):
			ds = append(ds, diag.New(diag.BadParamValue, "parameter %q = %q is not a single subject token (no dots, spaces, * or >)", tok.Text, v))
		}
		out[i] = v
	}
	if len(ds) > 0 {
		return "", ds
	}
	s := p.Join(out)
	if !concreteSubject(p, s) {
		return "", []diag.Diagnostic{diag.New(diag.SubjectMismatch, "internal error: resolved subject %q is not a valid concrete subject", s)}
	}
	return s, nil
}

func concreteSubject(p Protocol, s string) bool {
	if s == "" {
		return false
	}
	for _, tok := range p.Split(s) {
		if !p.ValidToken(tok) {
			return false
		}
	}
	return true
}

// Match reports whether a concrete subject matches the template. Param tokens
// match any single token; when params has a value for one, the token must
// equal it.
func Match(p Protocol, t Template, subject string, params map[string]string) bool {
	toks := p.Split(subject)
	for i, tok := range t.Tokens {
		if tok.Kind == Tail {
			return len(toks) > i
		}
		if i >= len(toks) {
			return false
		}
		switch tok.Kind {
		case Literal:
			if toks[i] != tok.Text {
				return false
			}
		case Param:
			if v, ok := params[tok.Text]; ok && v != toks[i] {
				return false
			}
		}
	}
	return len(toks) == len(t.Tokens)
}

// Overlaps reports whether a wildcard pattern matches an address that may
// itself contain parameters. A parameter on either side matches any single
// token; the address must not contain wildcards.
func Overlaps(pattern, address Template) bool {
	if address.HasWildcard() {
		return false
	}
	for i, pt := range pattern.Tokens {
		if pt.Kind == Tail {
			return len(address.Tokens) > i
		}
		if i >= len(address.Tokens) {
			return false
		}
		at := address.Tokens[i]
		if pt.Kind == Literal && at.Kind == Literal && pt.Text != at.Text {
			return false
		}
	}
	return len(address.Tokens) == len(pattern.Tokens)
}
