// Package graph turns the catalog into a graph of services and the subjects
// that connect them, as declared in the documents, and flags subjects whose
// services may use different brokers or disagree on the payload schema.
package graph

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/lewlazarus/asyncapi-playground/internal/catalog"
	"github.com/lewlazarus/asyncapi-playground/internal/docnode"
)

// Graph is the declared architecture of the loaded services.
type Graph struct {
	Nodes []Node `json:"nodes"`
	Edges []Edge `json:"edges"`
}

// Node is a service or a subject.
type Node struct {
	ID      string       `json:"id"`
	Kind    string       `json:"kind"` // "service" or "subject"
	Label   string       `json:"label"`
	Service *ServiceNode `json:"service,omitempty"`
	Subject *SubjectNode `json:"subject,omitempty"`
}

// ServiceNode describes a service node.
type ServiceNode struct {
	Name    string `json:"name"`
	Title   string `json:"title"`
	Version string `json:"version"`
}

// SubjectNode describes a subject node.
type SubjectNode struct {
	Address  string    `json:"address"`
	Wildcard bool      `json:"wildcard"`
	Hosts    []string  `json:"hosts"`
	Messages []Message `json:"messages"`
	Warnings []Warning `json:"warnings"`
}

// Message is a message used on a subject by one operation.
type Message struct {
	Service   string `json:"service"`
	Operation string `json:"operation"`
	Name      string `json:"name"`
}

// Warning is a problem declared in the documents.
type Warning struct {
	Kind       string     `json:"kind"` // "different-brokers" or "schema-mismatch"
	Message    string     `json:"message"`
	Hosts      []HostUse  `json:"hosts,omitempty"`
	Mismatches []Mismatch `json:"mismatches,omitempty"`
}

// HostUse lists the server hosts a service's document names.
type HostUse struct {
	Service string   `json:"service"`
	Hosts   []string `json:"hosts"`
}

// Mismatch is a payload schema disagreement between two operations.
type Mismatch struct {
	A          string   `json:"a"` // operation ref
	B          string   `json:"b"`
	MessageA   string   `json:"messageA"`
	MessageB   string   `json:"messageB"`
	Properties []string `json:"properties"`
}

// Edge is one operation, or a pattern match between two subjects.
type Edge struct {
	ID     string `json:"id"`
	Source string `json:"source"`
	Target string `json:"target"`
	// Kind is "publishes", "subscribes" or "pattern".
	Kind string `json:"kind"`
	// Style is "solid", "dashed" (request/reply) or "dotted" (pattern match).
	Style         string   `json:"style"`
	Operation     string   `json:"operation,omitempty"`
	Service       string   `json:"service,omitempty"`
	Action        string   `json:"action,omitempty"`
	Queue         string   `json:"queue,omitempty"`
	Label         string   `json:"label,omitempty"`
	Messages      []string `json:"messages,omitempty"`
	ReplyMessages []string `json:"replyMessages,omitempty"`
	// Tags are the operation's tag names, in document order.
	Tags []string `json:"tags,omitempty"`
}

// ServiceID and SubjectID return node IDs.
func ServiceID(name string) string { return "service:" + name }
func SubjectID(addr string) string { return "subject:" + addr }

// Build creates the graph of every loaded service.
func Build(c *catalog.Catalog) Graph {
	g := Graph{Nodes: []Node{}, Edges: []Edge{}}
	for _, s := range c.LoadedServices() {
		g.Nodes = append(g.Nodes, Node{
			ID: ServiceID(s.Name), Kind: "service", Label: cmp.Or(s.Info.Title, s.Name),
			Service: &ServiceNode{Name: s.Name, Title: s.Info.Title, Version: s.Info.Version},
		})
	}
	for _, e := range c.Subjects() {
		sn := &SubjectNode{Address: e.Address, Wildcard: e.Template.HasWildcard(), Hosts: []string{}, Messages: []Message{}, Warnings: []Warning{}}
		for _, op := range e.Operations {
			for _, m := range op.Messages {
				sn.Messages = append(sn.Messages, Message{Service: op.Service.Name, Operation: op.ID, Name: m.Name})
			}
			g.Edges = append(g.Edges, operationEdge(op))
		}
		sn.Hosts, sn.Warnings = hostWarnings(e.Operations, sn.Warnings)
		if w, ok := schemaWarning(e.Operations); ok {
			sn.Warnings = append(sn.Warnings, w)
		}
		g.Nodes = append(g.Nodes, Node{ID: SubjectID(e.Address), Kind: "subject", Label: e.Address, Subject: sn})

		var patterns []string
		for _, op := range e.PatternMatches {
			addr := op.Address()
			if !slices.Contains(patterns, addr) {
				patterns = append(patterns, addr)
			}
		}
		for _, p := range patterns {
			g.Edges = append(g.Edges, Edge{
				ID: "pattern:" + e.Address + "->" + p, Source: SubjectID(e.Address), Target: SubjectID(p),
				Kind: "pattern", Style: "dotted", Label: "pattern match",
			})
		}
	}
	return g
}

func operationEdge(op *catalog.Operation) Edge {
	e := Edge{
		ID:        "op:" + op.Ref(),
		Operation: op.Ref(),
		Service:   op.Service.Name,
		Action:    op.Action,
		Queue:     op.Queue,
		Style:     "solid",
	}
	for _, m := range op.Messages {
		e.Messages = append(e.Messages, m.Name)
	}
	for _, t := range op.Tags {
		e.Tags = append(e.Tags, t.Name)
	}
	if op.Action == "send" {
		e.Kind, e.Source, e.Target = "publishes", ServiceID(op.Service.Name), SubjectID(op.Address())
	} else {
		e.Kind, e.Source, e.Target = "subscribes", SubjectID(op.Address()), ServiceID(op.Service.Name)
		if op.Queue != "" {
			e.Label = "queue " + op.Queue
		}
	}
	if op.Reply != nil {
		e.Style = "dashed"
		for _, m := range op.Reply.Messages {
			e.ReplyMessages = append(e.ReplyMessages, m.Name)
		}
	}
	return e
}

// hostWarnings collects the NATS server hosts of the services on a subject and
// warns when two services name no host in common.
func hostWarnings(ops []*catalog.Operation, ws []Warning) ([]string, []Warning) {
	var uses []HostUse
	all := []string{}
	for _, op := range ops {
		if slices.ContainsFunc(uses, func(u HostUse) bool { return u.Service == op.Service.Name }) {
			continue
		}
		var hosts []string
		for _, s := range op.Service.Servers {
			if s.IsNATS() && !slices.Contains(hosts, s.Host) {
				hosts = append(hosts, s.Host)
			}
		}
		if len(hosts) == 0 {
			continue
		}
		uses = append(uses, HostUse{Service: op.Service.Name, Hosts: hosts})
		for _, h := range hosts {
			if !slices.Contains(all, h) {
				all = append(all, h)
			}
		}
	}
	slices.Sort(all)
	for i := range uses {
		for j := i + 1; j < len(uses); j++ {
			if !slices.ContainsFunc(uses[i].Hosts, func(h string) bool { return slices.Contains(uses[j].Hosts, h) }) {
				return all, append(ws, Warning{
					Kind:    "different-brokers",
					Message: "the services on this subject name different server hosts; they may be different brokers",
					Hosts:   uses,
				})
			}
		}
	}
	return all, ws
}

// schemaWarning compares the payload schemas of operations from different
// services on one subject.
func schemaWarning(ops []*catalog.Operation) (Warning, bool) {
	var mismatches []Mismatch
	for i, a := range ops {
		for _, b := range ops[i+1:] {
			if a.Service == b.Service {
				continue
			}
			for _, pair := range messagePairs(a, b) {
				na := normalizedPayload(pair[0])
				nb := normalizedPayload(pair[1])
				if docnode.Equal(na, nb) {
					continue
				}
				mismatches = append(mismatches, Mismatch{
					A: a.Ref(), B: b.Ref(), MessageA: pair[0].Name, MessageB: pair[1].Name,
					Properties: diffProperties(na, nb),
				})
			}
		}
	}
	if len(mismatches) == 0 {
		return Warning{}, false
	}
	var names []string
	for _, m := range mismatches {
		for _, ref := range []string{m.A, m.B} {
			svc, _, _ := strings.Cut(ref, ".")
			if !slices.Contains(names, svc) {
				names = append(names, svc)
			}
		}
	}
	return Warning{
		Kind:       "schema-mismatch",
		Message:    fmt.Sprintf("services %s use different payload schemas on this subject", strings.Join(names, ", ")),
		Mismatches: mismatches,
	}, true
}

// messagePairs pairs messages of two operations by name; two operations with
// one message each are paired whatever the names.
func messagePairs(a, b *catalog.Operation) [][2]*catalog.Message {
	if len(a.Messages) == 1 && len(b.Messages) == 1 {
		return [][2]*catalog.Message{{a.Messages[0], b.Messages[0]}}
	}
	var out [][2]*catalog.Message
	for _, ma := range a.Messages {
		for _, mb := range b.Messages {
			if ma.Name == mb.Name {
				out = append(out, [2]*catalog.Message{ma, mb})
			}
		}
	}
	return out
}

func normalizedPayload(m *catalog.Message) *docnode.Node {
	if m.PayloadPointer == "" {
		return docnode.NewNull()
	}
	doc := m.Service.Doc
	return normalize(doc, doc.Lookup(m.PayloadPointer), nil)
}

// normalize resolves refs, unwraps single-entry allOf, and drops keys that do
// not change what a payload may contain.
func normalize(doc, n *docnode.Node, stack []string) *docnode.Node {
	if n == nil {
		return docnode.NewNull()
	}
	switch n.Kind {
	case docnode.Array:
		out := docnode.NewArray()
		out.Items = []*docnode.Node{}
		for _, it := range n.Items {
			out.Items = append(out.Items, normalize(doc, it, stack))
		}
		return out
	case docnode.Object:
	default:
		return n.Clone()
	}
	if r, ok := n.Get("$ref").Str(); ok && strings.HasPrefix(r, "#") {
		if slices.Contains(stack, r) {
			return docnode.NewString("$ref:" + r)
		}
		return normalize(doc, doc.Lookup(r[1:]), append(stack, r))
	}
	out := docnode.NewObject()
	for _, f := range n.Fields {
		switch {
		case f.Key == "description" || f.Key == "examples" || f.Key == "title" || strings.HasPrefix(f.Key, "x-"):
			continue
		case f.Key == "properties" && f.Value.Kind == docnode.Object:
			props := docnode.NewObject()
			for _, p := range f.Value.Fields {
				props.Set(p.Key, normalize(doc, p.Value, stack))
			}
			out.Set(f.Key, props)
		default:
			out.Set(f.Key, normalize(doc, f.Value, stack))
		}
	}
	if all := out.Get("allOf"); all != nil && all.Kind == docnode.Array && len(all.Items) == 1 && len(out.Fields) == 1 {
		return all.Items[0]
	}
	return out
}

// diffProperties names the top-level properties that differ, including
// changes to whether they are required.
func diffProperties(a, b *docnode.Node) []string {
	pa, pb := a.Get("properties"), b.Get("properties")
	if pa == nil && pb == nil {
		return []string{"(root)"}
	}
	var names []string
	add := func(name string) {
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	for _, props := range []*docnode.Node{pa, pb} {
		if props == nil {
			continue
		}
		for _, f := range props.Fields {
			if !docnode.Equal(pa.Get(f.Key), pb.Get(f.Key)) {
				add(f.Key)
			}
		}
	}
	ra, rb := required(a), required(b)
	for _, n := range ra {
		if !slices.Contains(rb, n) {
			add(n)
		}
	}
	for _, n := range rb {
		if !slices.Contains(ra, n) {
			add(n)
		}
	}
	rest := func(n *docnode.Node) *docnode.Node {
		o := docnode.NewObject()
		for _, f := range n.Fields {
			if f.Key != "properties" && f.Key != "required" {
				o.Set(f.Key, f.Value)
			}
		}
		return o
	}
	if !docnode.Equal(rest(a), rest(b)) {
		add("(root)")
	}
	slices.Sort(names)
	return names
}

func required(n *docnode.Node) []string {
	var out []string
	if r := n.Get("required"); r != nil && r.Kind == docnode.Array {
		for _, it := range r.Items {
			out = append(out, it.Scalar)
		}
	}
	return out
}
