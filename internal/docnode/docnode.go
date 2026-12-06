// Package docnode holds a JSON-compatible document tree that keeps object key
// order and the source position of every value. Documents are read from YAML or
// JSON into this tree so that output (examples, skeletons, converted sources)
// keeps the order the author wrote, and diagnostics can point at lines.
package docnode

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Kind is the JSON type of a node.
type Kind int

const (
	Null Kind = iota
	Bool
	Number
	String
	Object
	Array
)

func (k Kind) String() string {
	switch k {
	case Null:
		return "null"
	case Bool:
		return "boolean"
	case Number:
		return "number"
	case String:
		return "string"
	case Object:
		return "object"
	case Array:
		return "array"
	}
	return "unknown"
}

// Field is one member of an object, in source order.
type Field struct {
	Key   string
	Value *Node
}

// Node is one value of a document.
type Node struct {
	Kind Kind
	// Scalar holds the text of a string, the JSON text of a number, or
	// "true"/"false" for a boolean.
	Scalar string
	Fields []Field
	Items  []*Node
	Line   int
	Column int

	index map[string]int
}

// NewString returns a string node.
func NewString(s string) *Node { return &Node{Kind: String, Scalar: s} }

// NewNumber returns a number node from its JSON text.
func NewNumber(text string) *Node { return &Node{Kind: Number, Scalar: text} }

// NewBool returns a boolean node.
func NewBool(b bool) *Node { return &Node{Kind: Bool, Scalar: strconv.FormatBool(b)} }

// NewNull returns a null node.
func NewNull() *Node { return &Node{Kind: Null} }

// NewObject returns an empty object node.
func NewObject() *Node { return &Node{Kind: Object} }

// NewArray returns an array node with the given items.
func NewArray(items ...*Node) *Node { return &Node{Kind: Array, Items: items} }

// Set appends or replaces a member of an object node.
func (n *Node) Set(key string, v *Node) {
	if i, ok := n.lookupIndex(key); ok {
		n.Fields[i].Value = v
		return
	}
	n.Fields = append(n.Fields, Field{Key: key, Value: v})
	if n.index != nil {
		n.index[key] = len(n.Fields) - 1
	}
}

func (n *Node) lookupIndex(key string) (int, bool) {
	if n.index == nil {
		if len(n.Fields) < 8 {
			for i, f := range n.Fields {
				if f.Key == key {
					return i, true
				}
			}
			return 0, false
		}
		n.index = make(map[string]int, len(n.Fields))
		for i, f := range n.Fields {
			n.index[f.Key] = i
		}
	}
	i, ok := n.index[key]
	return i, ok
}

// Get returns an object member, or nil when n is not an object or has no such key.
func (n *Node) Get(key string) *Node {
	if n == nil || n.Kind != Object {
		return nil
	}
	if i, ok := n.lookupIndex(key); ok {
		return n.Fields[i].Value
	}
	return nil
}

// Has reports whether an object node has the key.
func (n *Node) Has(key string) bool {
	if n == nil || n.Kind != Object {
		return false
	}
	_, ok := n.lookupIndex(key)
	return ok
}

// Str returns the string value of a string node and whether n is one.
func (n *Node) Str() (string, bool) {
	if n == nil || n.Kind != String {
		return "", false
	}
	return n.Scalar, true
}

// StringOr returns the string value, or def when n is not a string.
func (n *Node) StringOr(def string) string {
	if s, ok := n.Str(); ok {
		return s
	}
	return def
}

// Float returns the value of a number node.
func (n *Node) Float() (float64, bool) {
	if n == nil || n.Kind != Number {
		return 0, false
	}
	f, err := strconv.ParseFloat(n.Scalar, 64)
	return f, err == nil
}

// Lookup resolves a JSON pointer ("" or "/a/b") relative to n.
func (n *Node) Lookup(ptr string) *Node {
	if ptr == "" {
		return n
	}
	if !strings.HasPrefix(ptr, "/") {
		return nil
	}
	cur := n
	for _, tok := range strings.Split(ptr[1:], "/") {
		tok = UnescapeToken(tok)
		switch {
		case cur == nil:
			return nil
		case cur.Kind == Object:
			cur = cur.Get(tok)
		case cur.Kind == Array:
			i, err := strconv.Atoi(tok)
			if err != nil || i < 0 || i >= len(cur.Items) {
				return nil
			}
			cur = cur.Items[i]
		default:
			return nil
		}
	}
	return cur
}

// EscapeToken escapes one JSON pointer reference token.
func EscapeToken(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "~", "~0"), "/", "~1")
}

// UnescapeToken reverses EscapeToken.
func UnescapeToken(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "~1", "/"), "~0", "~")
}

// Pointer joins reference tokens into a JSON pointer, escaping each one.
func Pointer(tokens ...string) string {
	var b strings.Builder
	for _, t := range tokens {
		b.WriteByte('/')
		b.WriteString(EscapeToken(t))
	}
	return b.String()
}

// Walk calls fn for n and every descendant, with each node's JSON pointer.
func (n *Node) Walk(fn func(ptr string, v *Node)) {
	n.walk("", fn)
}

func (n *Node) walk(ptr string, fn func(string, *Node)) {
	if n == nil {
		return
	}
	fn(ptr, n)
	switch n.Kind {
	case Object:
		for _, f := range n.Fields {
			f.Value.walk(ptr+"/"+EscapeToken(f.Key), fn)
		}
	case Array:
		for i, it := range n.Items {
			it.walk(ptr+"/"+strconv.Itoa(i), fn)
		}
	}
}

// Clone returns a deep copy without source positions.
func (n *Node) Clone() *Node {
	if n == nil {
		return nil
	}
	c := &Node{Kind: n.Kind, Scalar: n.Scalar}
	for _, f := range n.Fields {
		c.Fields = append(c.Fields, Field{Key: f.Key, Value: f.Value.Clone()})
	}
	for _, it := range n.Items {
		c.Items = append(c.Items, it.Clone())
	}
	return c
}

// Equal reports whether two trees hold the same JSON value. Object member
// order is ignored; numbers compare by value.
func Equal(a, b *Node) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a.Kind != b.Kind {
		return false
	}
	switch a.Kind {
	case Null:
		return true
	case Number:
		fa, _ := a.Float()
		fb, _ := b.Float()
		return fa == fb
	case Bool, String:
		return a.Scalar == b.Scalar
	case Array:
		if len(a.Items) != len(b.Items) {
			return false
		}
		for i := range a.Items {
			if !Equal(a.Items[i], b.Items[i]) {
				return false
			}
		}
		return true
	case Object:
		if len(a.Fields) != len(b.Fields) {
			return false
		}
		for _, f := range a.Fields {
			if !b.Has(f.Key) || !Equal(f.Value, b.Get(f.Key)) {
				return false
			}
		}
		return true
	}
	return false
}

// MarshalJSON writes compact JSON with object members in source order.
func (n *Node) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer
	n.writeJSON(&buf)
	return buf.Bytes(), nil
}

// JSON returns compact JSON with object members in source order.
func (n *Node) JSON() []byte {
	b, _ := n.MarshalJSON()
	return b
}

// IndentJSON returns JSON indented by two spaces with a trailing newline.
func (n *Node) IndentJSON() []byte {
	var out bytes.Buffer
	_ = json.Indent(&out, n.JSON(), "", "  ")
	out.WriteByte('\n')
	return out.Bytes()
}

func (n *Node) writeJSON(buf *bytes.Buffer) {
	if n == nil {
		buf.WriteString("null")
		return
	}
	switch n.Kind {
	case Null:
		buf.WriteString("null")
	case Bool, Number:
		buf.WriteString(n.Scalar)
	case String:
		writeJSONString(buf, n.Scalar)
	case Array:
		buf.WriteByte('[')
		for i, it := range n.Items {
			if i > 0 {
				buf.WriteByte(',')
			}
			it.writeJSON(buf)
		}
		buf.WriteByte(']')
	case Object:
		buf.WriteByte('{')
		for i, f := range n.Fields {
			if i > 0 {
				buf.WriteByte(',')
			}
			writeJSONString(buf, f.Key)
			buf.WriteByte(':')
			f.Value.writeJSON(buf)
		}
		buf.WriteByte('}')
	}
}

func writeJSONString(buf *bytes.Buffer, s string) {
	enc := json.NewEncoder(buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	buf.Truncate(buf.Len() - 1) // drop the encoder's newline
}

// ToAny converts the tree to map[string]any, []any, json.Number, string, bool
// and nil, the form JSON Schema validators accept.
func (n *Node) ToAny() any {
	if n == nil {
		return nil
	}
	switch n.Kind {
	case Bool:
		return n.Scalar == "true"
	case Number:
		return json.Number(n.Scalar)
	case String:
		return n.Scalar
	case Array:
		out := make([]any, len(n.Items))
		for i, it := range n.Items {
			out[i] = it.ToAny()
		}
		return out
	case Object:
		out := make(map[string]any, len(n.Fields))
		for _, f := range n.Fields {
			out[f.Key] = f.Value.ToAny()
		}
		return out
	}
	return nil
}

// SyntaxError is a parse error with a 1-based source position.
type SyntaxError struct {
	Line, Column int
	Msg          string
}

func (e *SyntaxError) Error() string {
	if e.Line > 0 {
		return fmt.Sprintf("line %d: %s", e.Line, e.Msg)
	}
	return e.Msg
}

// ParseYAML reads a YAML document. Anchors and aliases are expanded.
func ParseYAML(data []byte) (*Node, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, yamlError(err)
	}
	if doc.Kind == 0 || len(doc.Content) == 0 {
		return NewNull(), nil
	}
	return fromYAML(doc.Content[0], 0)
}

func yamlError(err error) error {
	msg := strings.TrimPrefix(err.Error(), "yaml: ")
	var line int
	if rest, ok := strings.CutPrefix(msg, "line "); ok {
		if i := strings.IndexByte(rest, ':'); i > 0 {
			if l, err := strconv.Atoi(rest[:i]); err == nil {
				line = l
				msg = strings.TrimSpace(rest[i+1:])
			}
		}
	}
	return &SyntaxError{Line: line, Msg: msg}
}

func fromYAML(y *yaml.Node, depth int) (*Node, error) {
	if depth > 200 {
		return nil, &SyntaxError{Line: y.Line, Column: y.Column, Msg: "document nested too deeply"}
	}
	switch y.Kind {
	case yaml.AliasNode:
		return fromYAML(y.Alias, depth+1)
	case yaml.DocumentNode:
		if len(y.Content) == 0 {
			return NewNull(), nil
		}
		return fromYAML(y.Content[0], depth+1)
	case yaml.MappingNode:
		n := &Node{Kind: Object, Line: y.Line, Column: y.Column}
		for i := 0; i+1 < len(y.Content); i += 2 {
			k, v := y.Content[i], y.Content[i+1]
			if k.Kind != yaml.ScalarNode {
				return nil, &SyntaxError{Line: k.Line, Column: k.Column, Msg: "mapping keys must be scalars"}
			}
			if k.Tag == "!!merge" {
				return nil, &SyntaxError{Line: k.Line, Column: k.Column, Msg: "merge keys are not supported"}
			}
			val, err := fromYAML(v, depth+1)
			if err != nil {
				return nil, err
			}
			if n.Has(k.Value) {
				return nil, &SyntaxError{Line: k.Line, Column: k.Column, Msg: fmt.Sprintf("duplicate key %q", k.Value)}
			}
			n.Set(k.Value, val)
		}
		return n, nil
	case yaml.SequenceNode:
		n := &Node{Kind: Array, Line: y.Line, Column: y.Column, Items: []*Node{}}
		for _, c := range y.Content {
			it, err := fromYAML(c, depth+1)
			if err != nil {
				return nil, err
			}
			n.Items = append(n.Items, it)
		}
		return n, nil
	case yaml.ScalarNode:
		n := scalarFromYAML(y)
		n.Line, n.Column = y.Line, y.Column
		return n, nil
	}
	return nil, &SyntaxError{Line: y.Line, Column: y.Column, Msg: "unsupported YAML node"}
}

func scalarFromYAML(y *yaml.Node) *Node {
	switch y.ShortTag() {
	case "!!null":
		return NewNull()
	case "!!bool":
		var b bool
		if y.Decode(&b) == nil {
			return NewBool(b)
		}
	case "!!int":
		var i int64
		if y.Decode(&i) == nil {
			return NewNumber(strconv.FormatInt(i, 10))
		}
		var u uint64
		if y.Decode(&u) == nil {
			return NewNumber(strconv.FormatUint(u, 10))
		}
	case "!!float":
		var f float64
		if y.Decode(&f) == nil && !math.IsInf(f, 0) && !math.IsNaN(f) {
			return NewNumber(strconv.FormatFloat(f, 'g', -1, 64))
		}
	}
	return NewString(y.Value)
}

// ParseJSON reads one JSON value. Trailing data is an error.
func ParseJSON(data []byte) (*Node, error) {
	p := &jsonParser{data: data, dec: json.NewDecoder(bytes.NewReader(data))}
	p.dec.UseNumber()
	n, err := p.value(0)
	if err != nil {
		return nil, err
	}
	if _, err := p.dec.Token(); err != io.EOF {
		line, col := p.position(p.dec.InputOffset())
		return nil, &SyntaxError{Line: line, Column: col, Msg: "unexpected data after the JSON value"}
	}
	return n, nil
}

type jsonParser struct {
	data []byte
	dec  *json.Decoder
}

func (p *jsonParser) position(off int64) (int, int) {
	line, col := 1, 1
	for i := int64(0); i < off && i < int64(len(p.data)); i++ {
		if p.data[i] == '\n' {
			line++
			col = 1
		} else {
			col++
		}
	}
	return line, col
}

// next reads a token and returns it with the offset where it starts.
func (p *jsonParser) next() (json.Token, int64, error) {
	off := p.dec.InputOffset()
	for off < int64(len(p.data)) {
		c := p.data[off]
		if c != ' ' && c != '\t' && c != '\n' && c != '\r' && c != ':' && c != ',' {
			break
		}
		off++
	}
	tok, err := p.dec.Token()
	if err != nil {
		var se *json.SyntaxError
		if errors.As(err, &se) {
			line, col := p.position(se.Offset)
			return nil, off, &SyntaxError{Line: line, Column: col, Msg: se.Error()}
		}
		if err == io.EOF {
			err = io.ErrUnexpectedEOF
		}
		line, col := p.position(off)
		return nil, off, &SyntaxError{Line: line, Column: col, Msg: err.Error()}
	}
	return tok, off, nil
}

func (p *jsonParser) value(depth int) (*Node, error) {
	tok, off, err := p.next()
	if err != nil {
		return nil, err
	}
	return p.fromToken(tok, off, depth)
}

func (p *jsonParser) fromToken(tok json.Token, off int64, depth int) (*Node, error) {
	line, col := p.position(off)
	if depth > 200 {
		return nil, &SyntaxError{Line: line, Column: col, Msg: "document nested too deeply"}
	}
	var n *Node
	switch t := tok.(type) {
	case nil:
		n = NewNull()
	case bool:
		n = NewBool(t)
	case json.Number:
		n = NewNumber(t.String())
	case string:
		n = NewString(t)
	case json.Delim:
		switch t {
		case '{':
			n = NewObject()
			for p.dec.More() {
				kt, koff, err := p.next()
				if err != nil {
					return nil, err
				}
				key, _ := kt.(string)
				if n.Has(key) {
					l, c := p.position(koff)
					return nil, &SyntaxError{Line: l, Column: c, Msg: fmt.Sprintf("duplicate key %q", key)}
				}
				v, err := p.value(depth + 1)
				if err != nil {
					return nil, err
				}
				n.Set(key, v)
			}
		case '[':
			n = NewArray()
			n.Items = []*Node{}
			for p.dec.More() {
				v, err := p.value(depth + 1)
				if err != nil {
					return nil, err
				}
				n.Items = append(n.Items, v)
			}
		}
		if _, _, err := p.next(); err != nil { // closing delimiter
			return nil, err
		}
	}
	n.Line, n.Column = line, col
	return n, nil
}

// ToYAML converts the tree to a YAML node in block style.
func (n *Node) ToYAML() *yaml.Node {
	if n == nil {
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "null"}
	}
	switch n.Kind {
	case Null:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "null"}
	case Bool:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: n.Scalar}
	case Number:
		tag := "!!float"
		if _, err := strconv.ParseInt(n.Scalar, 10, 64); err == nil {
			tag = "!!int"
		}
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: tag, Value: n.Scalar}
	case String:
		y := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: n.Scalar}
		if strings.Contains(n.Scalar, "\n") {
			y.Style = yaml.LiteralStyle
		}
		return y
	case Array:
		y := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		for _, it := range n.Items {
			y.Content = append(y.Content, it.ToYAML())
		}
		return y
	default:
		y := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		for _, f := range n.Fields {
			y.Content = append(y.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: f.Key}, f.Value.ToYAML())
		}
		return y
	}
}

// YAML encodes the tree as YAML with two-space indentation.
func (n *Node) YAML() []byte {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	_ = enc.Encode(n.ToYAML())
	_ = enc.Close()
	return buf.Bytes()
}
