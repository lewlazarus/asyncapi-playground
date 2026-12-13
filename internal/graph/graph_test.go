package graph

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/lewlazarus/asyncapi-playground/internal/catalog"
	"github.com/lewlazarus/asyncapi-playground/internal/project"
)

func build(t *testing.T, fixture string) Graph {
	t.Helper()
	cfg, _ := filepath.Abs(filepath.Join("..", "..", "testdata", "projects", fixture, "asyncapi-gen.yaml"))
	c, ds := catalog.LoadProject(project.Options{ConfigPath: cfg})
	if c == nil {
		t.Fatal(ds)
	}
	return Build(c)
}

func node(g Graph, id string) *Node {
	for i := range g.Nodes {
		if g.Nodes[i].ID == id {
			return &g.Nodes[i]
		}
	}
	return nil
}

func edge(g Graph, id string) *Edge {
	for i := range g.Edges {
		if g.Edges[i].ID == id {
			return &g.Edges[i]
		}
	}
	return nil
}

func TestGraph_WEB70_WEB71_TwoServicesSharingASubjectAreConnected(t *testing.T) {
	g := build(t, "basic-pubsub")
	var ids []string
	for _, n := range g.Nodes {
		ids = append(ids, n.ID)
	}
	if !slices.Equal(ids, []string{"service:users", "service:billing", "subject:users.created"}) {
		t.Fatalf("nodes = %v", ids)
	}
	pub := edge(g, "op:users.publishUserCreated")
	sub := edge(g, "op:billing.onUserCreated")
	if pub.Kind != "publishes" || pub.Source != "service:users" || pub.Target != "subject:users.created" {
		t.Errorf("publish edge = %+v", pub)
	}
	if sub.Kind != "subscribes" || sub.Source != "subject:users.created" || sub.Target != "service:billing" || sub.Label != "queue billing" {
		t.Errorf("subscribe edge = %+v", sub)
	}
	s := node(g, "subject:users.created").Subject
	if len(s.Warnings) != 0 || !slices.Equal(s.Hosts, []string{"localhost:4222"}) || len(s.Messages) != 2 {
		t.Errorf("WEB-72/73 identical schemas and hosts must not warn: %+v", s)
	}
}

func TestGraph_WEB70_ReplyChannelsAreNotNodes(t *testing.T) {
	g := build(t, "request-reply")
	if len(g.Nodes) != 2 || node(g, "subject:users.get") == nil {
		t.Fatalf("nodes = %+v", g.Nodes)
	}
	e := edge(g, "op:users.handleGetUser")
	if e.Style != "dashed" || !slices.Equal(e.ReplyMessages, []string{"GetUserResponse"}) {
		t.Errorf("request/reply edge = %+v", e)
	}
}

func TestGraph_WEB71_PatternMatchEdges(t *testing.T) {
	g := build(t, "features")
	e := edge(g, "pattern:shipments.eu.updated->shipments.*.updated")
	if e == nil || e.Style != "dotted" || e.Source != "subject:shipments.eu.updated" || e.Target != "subject:shipments.*.updated" {
		t.Fatalf("pattern edge = %+v", e)
	}
	if n := node(g, "subject:shipments.*.updated"); n == nil || !n.Subject.Wildcard {
		t.Errorf("wildcard node = %+v", n)
	}
	if n := node(g, "subject:audit.>"); n == nil {
		t.Error("a pattern with no concrete match is still a node")
	}
}

func TestGraph_WEB72_DifferentBrokers(t *testing.T) {
	g := build(t, "features")
	s := node(g, "subject:orders.placed").Subject
	i := slices.IndexFunc(s.Warnings, func(w Warning) bool { return w.Kind == "different-brokers" })
	if i < 0 {
		t.Fatalf("warnings = %+v", s.Warnings)
	}
	if len(s.Warnings[i].Hosts) != 2 || !slices.Equal(s.Hosts, []string{"localhost:4222", "nats.edge.example.com:4222", "nats.staging.example.com:4222"}) {
		t.Errorf("hosts = %+v / %v", s.Warnings[i].Hosts, s.Hosts)
	}
}

func TestGraph_WEB73_SchemaMismatch(t *testing.T) {
	g := build(t, "features")
	s := node(g, "subject:orders.placed").Subject
	i := slices.IndexFunc(s.Warnings, func(w Warning) bool { return w.Kind == "schema-mismatch" })
	if i < 0 {
		t.Fatalf("warnings = %+v", s.Warnings)
	}
	m := s.Warnings[i].Mismatches[0]
	if m.A != "orders.publishOrderPlaced" || m.B != "shipping.onOrderPlaced" {
		t.Errorf("mismatch = %+v", m)
	}
	want := []string{"channel", "contact", "day", "express", "items", "labels", "note", "order_id", "placed_at", "priority", "ship_to", "site", "total", "weight"}
	if !slices.Equal(m.Properties, want) {
		t.Errorf("properties = %v\nwant %v", m.Properties, want)
	}
}

func TestGraph_WEB73_IgnoresDescriptionsExamplesAndExtensions(t *testing.T) {
	g := build(t, "basic-pubsub")
	// users and billing describe UserCreated with the same schema; both carry
	// descriptions, examples and x-go-type, which must not count.
	if w := node(g, "subject:users.created").Subject.Warnings; len(w) != 0 {
		t.Errorf("warnings = %+v", w)
	}
}

func TestGraph_WEB76_OperationEdgesCarryTags(t *testing.T) {
	g := build(t, "features")
	if e := edge(g, "op:orders.publishOrderPlaced"); e == nil || !slices.Equal(e.Tags, []string{"jetstream"}) {
		t.Errorf("tagged operation edge = %+v", e)
	}
	if e := edge(g, "op:orders.ping"); e == nil || e.Tags != nil {
		t.Errorf("untagged operation edge = %+v", e)
	}
}
