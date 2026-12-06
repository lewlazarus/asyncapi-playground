package payload

import (
	"strings"

	"github.com/lewlazarus/asyncapi-playground/internal/docnode"
)

const maxSkeletonDepth = 8

var formatPlaceholders = map[string]string{
	"date-time": "2026-01-02T15:04:05Z",
	"date":      "2026-01-02",
	"email":     "user@example.com",
	"uuid":      "00000000-0000-0000-0000-000000000000",
	"uri":       "https://example.com",
}

// Skeleton builds a deterministic starting payload from the schema at ptr in
// doc. Object members follow the schema's property order.
func Skeleton(doc *docnode.Node, ptr string) *docnode.Node {
	return skeleton(doc, doc.Lookup(ptr), 0)
}

func skeleton(doc, s *docnode.Node, depth int) *docnode.Node {
	if s == nil || s.Kind != docnode.Object || depth > maxSkeletonDepth {
		return docnode.NewNull()
	}
	if r, ok := s.Get("$ref").Str(); ok {
		if !strings.HasPrefix(r, "#") {
			return docnode.NewNull()
		}
		return skeleton(doc, doc.Lookup(r[1:]), depth+1)
	}
	if v := s.Get("default"); v != nil {
		return v.Clone()
	}
	for _, key := range []string{"examples", "enum"} {
		if v := s.Get(key); v != nil && v.Kind == docnode.Array && len(v.Items) > 0 {
			return v.Items[0].Clone()
		}
	}
	if v := s.Get("const"); v != nil {
		return v.Clone()
	}
	if all := s.Get("allOf"); all != nil && all.Kind == docnode.Array && len(all.Items) == 1 {
		return skeleton(doc, all.Items[0], depth+1)
	}
	for _, key := range []string{"oneOf", "anyOf"} {
		if branches := s.Get(key); branches != nil && branches.Kind == docnode.Array {
			for _, b := range branches.Items {
				if !isNullSchema(doc, b) {
					return skeleton(doc, b, depth+1)
				}
			}
			return docnode.NewNull()
		}
	}

	switch schemaType(s) {
	case "object":
		obj := docnode.NewObject()
		if props := s.Get("properties"); props != nil && props.Kind == docnode.Object {
			for _, f := range props.Fields {
				obj.Set(f.Key, skeleton(doc, f.Value, depth+1))
			}
		}
		return obj
	case "array":
		arr := docnode.NewArray()
		arr.Items = []*docnode.Node{}
		items := s.Get("items")
		if items != nil && items.Kind == docnode.Array {
			if len(items.Items) == 0 {
				return arr
			}
			items = items.Items[0]
		}
		if items != nil {
			arr.Items = append(arr.Items, skeleton(doc, items, depth+1))
		}
		return arr
	case "string":
		if p, ok := formatPlaceholders[s.Get("format").StringOr("")]; ok {
			return docnode.NewString(p)
		}
		return docnode.NewString("")
	case "integer", "number":
		if m := s.Get("minimum"); m != nil && m.Kind == docnode.Number {
			return m.Clone()
		}
		return docnode.NewNumber("0")
	case "boolean":
		return docnode.NewBool(false)
	}
	return docnode.NewNull()
}

// schemaType returns the schema's single non-null type, inferring object from
// properties when type is absent.
func schemaType(s *docnode.Node) string {
	t := s.Get("type")
	switch {
	case t == nil:
		if s.Has("properties") || s.Has("additionalProperties") {
			return "object"
		}
		if s.Has("items") {
			return "array"
		}
		return ""
	case t.Kind == docnode.String:
		return t.Scalar
	case t.Kind == docnode.Array:
		for _, it := range t.Items {
			if it.Scalar != "null" {
				return it.Scalar
			}
		}
	}
	return ""
}

func isNullSchema(doc, s *docnode.Node) bool {
	for range 32 {
		r, ok := s.Get("$ref").Str()
		if !ok || !strings.HasPrefix(r, "#") {
			break
		}
		s = doc.Lookup(r[1:])
	}
	if s == nil {
		return false
	}
	t := s.Get("type")
	if t.StringOr("") == "null" {
		return true
	}
	if t != nil && t.Kind == docnode.Array && len(t.Items) == 1 && t.Items[0].Scalar == "null" {
		return true
	}
	return false
}
