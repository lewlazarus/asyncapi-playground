package payload

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/lewlazarus/asyncapi-playground/internal/docnode"
)

// Tree is a schema prepared for display: references to component schemas are
// expanded once and named, nullable types are flagged, and properties keep
// schema order with their required markers.
type Tree struct {
	Ref         string            `json:"ref,omitempty"`
	Type        []string          `json:"type,omitempty"`
	Nullable    bool              `json:"nullable,omitempty"`
	Format      string            `json:"format,omitempty"`
	Title       string            `json:"title,omitempty"`
	Description string            `json:"description,omitempty"`
	Enum        []json.RawMessage `json:"enum,omitempty"`
	Const       json.RawMessage   `json:"const,omitempty"`
	Default     json.RawMessage   `json:"default,omitempty"`
	Examples    []json.RawMessage `json:"examples,omitempty"`
	// Constraints holds validation keywords such as minimum or pattern.
	Constraints map[string]json.RawMessage `json:"constraints,omitempty"`
	Properties  []TreeProperty             `json:"properties,omitempty"`
	// AdditionalProperties is the value schema of a map, or a closed object
	// marker when the document says additionalProperties: false.
	AdditionalProperties *Tree   `json:"additionalProperties,omitempty"`
	Closed               bool    `json:"closed,omitempty"`
	Items                *Tree   `json:"items,omitempty"`
	OneOf                []*Tree `json:"oneOf,omitempty"`
	AnyOf                []*Tree `json:"anyOf,omitempty"`
	AllOf                []*Tree `json:"allOf,omitempty"`
	Deprecated           bool    `json:"deprecated,omitempty"`
	GoType               string  `json:"goType,omitempty"`
	// Recursive is set where a reference to a schema already being expanded
	// was cut off.
	Recursive bool `json:"recursive,omitempty"`
}

// TreeProperty is one object property.
type TreeProperty struct {
	Name     string `json:"name"`
	Required bool   `json:"required,omitempty"`
	Schema   *Tree  `json:"schema"`
}

var constraintKeys = []string{
	"minimum", "exclusiveMinimum", "maximum", "exclusiveMaximum", "multipleOf",
	"minLength", "maxLength", "pattern", "minItems", "maxItems", "uniqueItems",
	"minProperties", "maxProperties", "contentEncoding", "contentMediaType",
}

// SchemaTree builds the display tree of the schema at ptr in doc, or nil when
// there is no schema there.
func SchemaTree(doc *docnode.Node, ptr string) *Tree {
	s := doc.Lookup(ptr)
	if s == nil {
		return nil
	}
	return buildTree(doc, s, nil)
}

const componentSchemas = "#/components/schemas/"

func buildTree(doc, s *docnode.Node, stack []string) *Tree {
	if s == nil || s.Kind != docnode.Object {
		return &Tree{}
	}
	if r, ok := s.Get("$ref").Str(); ok {
		t := &Tree{}
		if name, ok := strings.CutPrefix(r, componentSchemas); ok {
			t.Ref = docnode.UnescapeToken(name)
		}
		if slices.Contains(stack, r) || len(stack) > 32 {
			t.Recursive = true
			return t
		}
		target := doc.Lookup(strings.TrimPrefix(r, "#"))
		if !strings.HasPrefix(r, "#") || target == nil {
			return t
		}
		inner := buildTree(doc, target, append(stack, r))
		if inner.Ref == "" {
			inner.Ref = t.Ref
		}
		return inner
	}

	// allOf with one entry is how a described reference is written; show it
	// as the referenced type with the outer description.
	if all := s.Get("allOf"); all != nil && all.Kind == docnode.Array && len(all.Items) == 1 && schemaType(s) == "" {
		inner := *buildTree(doc, all.Items[0], stack)
		if d := s.Get("description").StringOr(""); d != "" {
			inner.Description = d
		}
		if tl := s.Get("title").StringOr(""); tl != "" {
			inner.Title = tl
		}
		return &inner
	}

	t := &Tree{
		Format:      s.Get("format").StringOr(""),
		Title:       s.Get("title").StringOr(""),
		Description: s.Get("description").StringOr(""),
		GoType:      s.Get("x-go-type").StringOr(""),
	}
	if d := s.Get("deprecated"); d != nil && d.Scalar == "true" {
		t.Deprecated = true
	}
	switch typ := s.Get("type"); {
	case typ == nil:
	case typ.Kind == docnode.String:
		t.Type = []string{typ.Scalar}
	case typ.Kind == docnode.Array:
		for _, it := range typ.Items {
			if it.Scalar == "null" {
				t.Nullable = true
			} else {
				t.Type = append(t.Type, it.Scalar)
			}
		}
	}
	if t.Type == nil {
		if st := schemaType(s); st != "" {
			t.Type = []string{st}
		}
	}
	if e := s.Get("enum"); e != nil && e.Kind == docnode.Array {
		for _, it := range e.Items {
			t.Enum = append(t.Enum, it.JSON())
		}
	}
	if c := s.Get("const"); c != nil {
		t.Const = c.JSON()
	}
	if d := s.Get("default"); d != nil {
		t.Default = d.JSON()
	}
	if ex := s.Get("examples"); ex != nil && ex.Kind == docnode.Array {
		for _, it := range ex.Items {
			t.Examples = append(t.Examples, it.JSON())
		}
	}
	for _, k := range constraintKeys {
		if v := s.Get(k); v != nil {
			if t.Constraints == nil {
				t.Constraints = map[string]json.RawMessage{}
			}
			t.Constraints[k] = v.JSON()
		}
	}

	var required []string
	if req := s.Get("required"); req != nil && req.Kind == docnode.Array {
		for _, it := range req.Items {
			required = append(required, it.Scalar)
		}
	}
	if props := s.Get("properties"); props != nil && props.Kind == docnode.Object {
		for _, f := range props.Fields {
			t.Properties = append(t.Properties, TreeProperty{
				Name:     f.Key,
				Required: slices.Contains(required, f.Key),
				Schema:   buildTree(doc, f.Value, stack),
			})
		}
	}
	if ap := s.Get("additionalProperties"); ap != nil {
		switch ap.Kind {
		case docnode.Bool:
			t.Closed = ap.Scalar == "false"
		case docnode.Object:
			t.AdditionalProperties = buildTree(doc, ap, stack)
		}
	}
	if items := s.Get("items"); items != nil && items.Kind == docnode.Object {
		t.Items = buildTree(doc, items, stack)
	}

	branches := func(key string) []*Tree {
		b := s.Get(key)
		if b == nil || b.Kind != docnode.Array {
			return nil
		}
		var out []*Tree
		for _, it := range b.Items {
			out = append(out, buildTree(doc, it, stack))
		}
		return out
	}
	t.AllOf = branches("allOf")
	t.AnyOf = branches("anyOf")
	t.OneOf = branches("oneOf")
	// A oneOf/anyOf of null and one other schema is that schema, nullable.
	for _, list := range []*[]*Tree{&t.OneOf, &t.AnyOf} {
		if len(*list) == 2 && t.Type == nil {
			for i, b := range *list {
				if slices.Equal(b.Type, []string{"null"}) && b.Ref == "" {
					other := *(*list)[1-i]
					other.Nullable = true
					if t.Description != "" {
						other.Description = t.Description
					}
					return &other
				}
			}
		}
	}
	return t
}
