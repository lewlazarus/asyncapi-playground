package server

import (
	"cmp"
	"net/http"
	"slices"
	"strings"

	"github.com/lewlazarus/asyncapi-playground/internal/catalog"
	"github.com/lewlazarus/asyncapi-playground/internal/diag"
	"github.com/lewlazarus/asyncapi-playground/internal/graph"
	"github.com/lewlazarus/asyncapi-playground/internal/payload"
	"github.com/lewlazarus/asyncapi-playground/internal/send"
)

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) catalog(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.catalogView(s.state().catalog))
}

func (s *Server) target(w http.ResponseWriter, r *http.Request) {
	c := s.state().catalog
	op, d := c.LookupTarget(r.PathValue("ref"))
	if d != nil {
		status := http.StatusBadRequest
		if d.Code == diag.UnknownRef {
			status = http.StatusNotFound
		}
		writeDiagnostics(w, status, []diag.Diagnostic{*d})
		return
	}
	writeJSON(w, http.StatusOK, viewOperation(c, op))
}

func httpStatus(st send.Status) int {
	switch st {
	case send.StatusNotFound:
		return http.StatusNotFound
	case send.StatusInvalid:
		return http.StatusBadRequest
	case send.StatusBroker:
		return http.StatusBadGateway
	}
	return http.StatusOK
}

func (s *Server) validate(w http.ResponseWriter, r *http.Request) {
	var in send.Input
	if !decode(w, r, &in) {
		return
	}
	v, st, ds := s.state().pipeline.Validate(in)
	if st != send.StatusOK {
		writeDiagnostics(w, httpStatus(st), ds)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) send(w http.ResponseWriter, r *http.Request) {
	var in send.Input
	if !decode(w, r, &in) {
		return
	}
	res, st, ds := s.state().pipeline.Send(r.Context(), in)
	if st != send.StatusOK {
		writeDiagnostics(w, httpStatus(st), ds)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

type reloadView struct {
	// Reloaded is false when loading failed and the previous catalog stays.
	Reloaded    bool              `json:"reloaded"`
	Catalog     catalogView       `json:"catalog"`
	Diagnostics []diag.Diagnostic `json:"diagnostics"`
}

func (s *Server) reload(w http.ResponseWriter, _ *http.Request) {
	if s.cfg.Load == nil {
		writeError(w, http.StatusNotImplemented, "reload is not configured")
		return
	}
	c, ds := s.cfg.Load()
	if ds == nil {
		ds = []diag.Diagnostic{}
	}
	s.mu.Lock()
	reloaded := c != nil
	if reloaded {
		s.st = s.newState(c)
	}
	cur := s.st.catalog
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, reloadView{Reloaded: reloaded, Catalog: s.catalogView(cur), Diagnostics: ds})
}

func (s *Server) loadedService(w http.ResponseWriter, r *http.Request) (*catalog.Catalog, *catalog.Service) {
	c := s.state().catalog
	name := r.PathValue("service")
	svc := c.Service(name)
	if svc == nil {
		writeError(w, http.StatusNotFound, "unknown service "+name)
		return nil, nil
	}
	if !svc.Loaded {
		var ds []diag.Diagnostic
		for _, d := range c.Diagnostics {
			if d.Service == name {
				ds = append(ds, d)
			}
		}
		writeDiagnostics(w, http.StatusNotFound, ds)
		return nil, nil
	}
	return c, svc
}

type referenceIndexView struct {
	Service    referenceServiceView `json:"service"`
	Servers    []serverView         `json:"servers"`
	Operations []targetSummaryLite  `json:"operations"`
	Channels   []channelSummary     `json:"channels"`
	Messages   []messageSummary     `json:"messages"`
	Schemas    []schemaSummary      `json:"schemas"`
}

type referenceServiceView struct {
	Name        string       `json:"name"`
	ID          string       `json:"id,omitempty"`
	Info        catalog.Info `json:"info"`
	Document    documentView `json:"document"`
	GeneratedBy string       `json:"generatedBy"`
	Counts      struct {
		Operations int `json:"operations"`
		Channels   int `json:"channels"`
		Messages   int `json:"messages"`
	} `json:"counts"`
}

type targetSummaryLite struct {
	ID       string  `json:"id"`
	Ref      string  `json:"ref"`
	Action   string  `json:"action"`
	Address  *string `json:"address"`
	Summary  string  `json:"summary,omitempty"`
	Target   bool    `json:"target"`
	Disabled bool    `json:"disabled"`
}

type channelSummary struct {
	ID      string  `json:"id"`
	Address *string `json:"address"`
	Title   string  `json:"title,omitempty"`
	Summary string  `json:"summary,omitempty"`
}

type messageSummary struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Title       string `json:"title,omitempty"`
	ContentType string `json:"contentType"`
}

type schemaSummary struct {
	Name   string `json:"name"`
	GoType string `json:"goType,omitempty"`
}

func (s *Server) referenceIndex(w http.ResponseWriter, r *http.Request) {
	_, svc := s.loadedService(w, r)
	if svc == nil {
		return
	}
	v := referenceIndexView{
		Servers:    serverViews(svc),
		Operations: []targetSummaryLite{},
		Channels:   []channelSummary{},
		Messages:   []messageSummary{},
		Schemas:    []schemaSummary{},
	}
	v.Service = referenceServiceView{Name: svc.Name, ID: svc.ID, Info: svc.Info, Document: docView(svc), GeneratedBy: "asyncapi-gen"}
	v.Service.Counts.Operations = len(svc.Operations)
	v.Service.Counts.Channels = len(svc.Channels)
	v.Service.Counts.Messages = len(svc.Messages)
	for _, op := range svc.Operations {
		var addr *string
		if op.Channel != nil {
			addr = op.Channel.Address
		}
		v.Operations = append(v.Operations, targetSummaryLite{
			ID: op.ID, Ref: op.Ref(), Action: op.Action, Address: addr, Summary: op.Summary,
			Target: op.IsTarget(), Disabled: op.Disabled(),
		})
	}
	for _, ch := range svc.Channels {
		v.Channels = append(v.Channels, channelSummary{ID: ch.ID, Address: ch.Address, Title: ch.Title, Summary: ch.Summary})
	}
	msgs := slices.Clone(svc.Messages)
	slices.SortStableFunc(msgs, func(a, b *catalog.Message) int { return cmp.Compare(a.Key, b.Key) })
	for _, m := range msgs {
		v.Messages = append(v.Messages, messageSummary{Key: m.Key, Name: m.Name, Title: m.Title, ContentType: m.ContentType})
	}
	for _, sc := range svc.Schemas {
		v.Schemas = append(v.Schemas, schemaSummary{Name: sc.Name, GoType: sc.GoType})
	}
	writeJSON(w, http.StatusOK, v)
}

type channelView struct {
	ID          string              `json:"id"`
	Address     *string             `json:"address"`
	Dynamic     bool                `json:"dynamic"`
	Title       string              `json:"title,omitempty"`
	Summary     string              `json:"summary,omitempty"`
	Description string              `json:"description,omitempty"`
	Parameters  []catalog.Parameter `json:"parameters"`
	Messages    []messageSummary    `json:"messages"`
	Operations  []targetSummaryLite `json:"operations"`
	SameSubject *sameSubjectView    `json:"sameSubject,omitempty"`
	Pointer     string              `json:"pointer"`
}

type schemaView struct {
	Name         string        `json:"name"`
	GoType       string        `json:"goType,omitempty"`
	Pointer      string        `json:"pointer"`
	Schema       *payload.Tree `json:"schema"`
	ReferencedBy struct {
		Messages []string `json:"messages"`
		Schemas  []string `json:"schemas"`
	} `json:"referencedBy"`
}

func (s *Server) referenceEntry(w http.ResponseWriter, r *http.Request) {
	c, svc := s.loadedService(w, r)
	if svc == nil {
		return
	}
	id := r.PathValue("id")
	notFound := func() { writeError(w, http.StatusNotFound, "no "+r.PathValue("kind")+" "+id+" in service "+svc.Name) }
	switch r.PathValue("kind") {
	case "operations":
		op := svc.Operation(id)
		if op == nil {
			notFound()
			return
		}
		writeJSON(w, http.StatusOK, viewOperation(c, op))
	case "channels":
		ch := svc.Channel(id)
		if ch == nil {
			notFound()
			return
		}
		v := channelView{
			ID: ch.ID, Address: ch.Address, Dynamic: ch.Address == nil, Title: ch.Title, Summary: ch.Summary,
			Description: ch.Description, Parameters: ch.Parameters, Pointer: ch.Pointer,
			Messages: []messageSummary{}, Operations: []targetSummaryLite{},
			SameSubject: sameSubject(c, svc, ch.Address),
		}
		if v.Parameters == nil {
			v.Parameters = []catalog.Parameter{}
		}
		for _, m := range ch.Messages {
			v.Messages = append(v.Messages, messageSummary{Key: m.Key, Name: m.Name, Title: m.Title, ContentType: m.ContentType})
		}
		for _, op := range ch.Operations {
			v.Operations = append(v.Operations, targetSummaryLite{ID: op.ID, Ref: op.Ref(), Action: op.Action, Address: ch.Address,
				Summary: op.Summary, Target: op.IsTarget(), Disabled: op.Disabled()})
		}
		writeJSON(w, http.StatusOK, v)
	case "messages":
		m := svc.Message(id)
		if m == nil {
			notFound()
			return
		}
		writeJSON(w, http.StatusOK, viewMessage(m))
	case "schemas":
		sc := svc.Schema(id)
		if sc == nil {
			notFound()
			return
		}
		v := schemaView{Name: sc.Name, GoType: sc.GoType, Pointer: sc.Pointer, Schema: payload.SchemaTree(svc.Doc, sc.Pointer)}
		v.ReferencedBy.Messages = append([]string{}, sc.ReferencedByMessages...)
		v.ReferencedBy.Schemas = append([]string{}, sc.ReferencedBySchemas...)
		writeJSON(w, http.StatusOK, v)
	default:
		writeError(w, http.StatusNotFound, `kind must be "operations", "channels", "messages" or "schemas"`)
	}
}

func (s *Server) document(w http.ResponseWriter, r *http.Request) {
	_, svc := s.loadedService(w, r)
	if svc == nil {
		return
	}
	format := r.URL.Query().Get("format")
	if format == "" {
		format = svc.Format
	}
	if format != "json" && format != "yaml" {
		writeError(w, http.StatusBadRequest, `format must be "json" or "yaml"`)
		return
	}
	ptr := r.URL.Query().Get("pointer")
	var body []byte
	switch {
	case ptr == "" && format == svc.Format:
		body = svc.Raw
	default:
		n := svc.Doc.Lookup(ptr)
		if n == nil {
			writeError(w, http.StatusNotFound, "no part of the document at "+ptr)
			return
		}
		if format == "json" {
			body = n.IndentJSON()
		} else {
			body = n.YAML()
		}
	}
	ct := "application/json; charset=utf-8"
	if format == "yaml" {
		ct = "application/yaml; charset=utf-8"
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(body)
}

func (s *Server) graph(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, graph.Build(s.state().catalog))
}

type searchResult struct {
	Kind    string `json:"kind"` // operation, subject, message or schema
	Service string `json:"service,omitempty"`
	ID      string `json:"id"`
	Label   string `json:"label"`
	// Ref is the operation ref, for operations.
	Ref string `json:"ref,omitempty"`
	// Address is set for operations and subjects.
	Address string `json:"address,omitempty"`
}

const maxSearchResults = 50

func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	out := []searchResult{}
	if q == "" {
		writeJSON(w, http.StatusOK, out)
		return
	}
	c := s.state().catalog
	match := func(ss ...string) bool {
		for _, s := range ss {
			if strings.Contains(strings.ToLower(s), q) {
				return true
			}
		}
		return false
	}
	for _, svc := range c.LoadedServices() {
		for _, op := range svc.Operations {
			if match(op.ID, op.Ref()) {
				out = append(out, searchResult{Kind: "operation", Service: svc.Name, ID: op.ID, Label: op.Ref(), Ref: op.Ref(), Address: op.Address()})
			}
		}
	}
	for _, e := range c.Subjects() {
		if match(e.Address) {
			out = append(out, searchResult{Kind: "subject", ID: e.Address, Label: e.Address, Address: e.Address})
		}
	}
	for _, svc := range c.LoadedServices() {
		for _, m := range svc.Messages {
			if match(m.Key, m.Name) {
				out = append(out, searchResult{Kind: "message", Service: svc.Name, ID: m.Key, Label: svc.Name + " · " + m.Name})
			}
		}
		for _, sc := range svc.Schemas {
			if match(sc.Name) {
				out = append(out, searchResult{Kind: "schema", Service: svc.Name, ID: sc.Name, Label: svc.Name + " · " + sc.Name})
			}
		}
	}
	if len(out) > maxSearchResults {
		out = out[:maxSearchResults]
	}
	writeJSON(w, http.StatusOK, out)
}
