package server

import (
	"encoding/json"
	"time"

	"github.com/lewlazarus/asyncapi-playground/internal/catalog"
	"github.com/lewlazarus/asyncapi-playground/internal/diag"
	"github.com/lewlazarus/asyncapi-playground/internal/payload"
	"github.com/lewlazarus/asyncapi-playground/internal/send"
)

type catalogView struct {
	Project     projectView       `json:"project"`
	LoadedAt    time.Time         `json:"loadedAt"`
	Connection  connectionView    `json:"connection"`
	Services    []serviceView     `json:"services"`
	Targets     []targetSummary   `json:"targets"`
	Diagnostics []diag.Diagnostic `json:"diagnostics"`
}

type projectView struct {
	ConfigPath string `json:"configPath"`
	Dir        string `json:"dir"`
}

type connectionView struct {
	// Server is the named document server picked at start-up, if any.
	Server string `json:"server,omitempty"`
	// URL is the override URL without user info, if any.
	URL string `json:"url,omitempty"`
}

type documentView struct {
	Path    string     `json:"path"`
	Format  string     `json:"format,omitempty"`
	ModTime *time.Time `json:"modTime,omitempty"`
}

type serviceView struct {
	Name        string            `json:"name"`
	ID          string            `json:"id,omitempty"`
	Title       string            `json:"title,omitempty"`
	Version     string            `json:"version,omitempty"`
	Loaded      bool              `json:"loaded"`
	Document    documentView      `json:"document"`
	Servers     []serverView      `json:"servers"`
	Diagnostics []diag.Diagnostic `json:"diagnostics"`
}

type serverView struct {
	Name            string `json:"name"`
	Host            string `json:"host"`
	Protocol        string `json:"protocol"`
	ProtocolVersion string `json:"protocolVersion,omitempty"`
	Description     string `json:"description,omitempty"`
	Usable          bool   `json:"usable"`
}

type targetSummary struct {
	Ref            string   `json:"ref"`
	Service        string   `json:"service"`
	OperationID    string   `json:"operationId"`
	Action         string   `json:"action"`
	Address        string   `json:"address"`
	Wildcard       bool     `json:"wildcard"`
	Parameters     []string `json:"parameters"`
	DefaultMode    string   `json:"defaultMode"`
	Badge          string   `json:"badge"`
	Modes          []string `json:"modes"`
	Stream         string   `json:"stream,omitempty"`
	Queue          string   `json:"queue,omitempty"`
	HasReply       bool     `json:"hasReply"`
	Disabled       bool     `json:"disabled"`
	DisabledReason string   `json:"disabledReason,omitempty"`
	Summary        string   `json:"summary,omitempty"`
}

func (s *Server) catalogView(c *catalog.Catalog) catalogView {
	v := catalogView{
		Project:     projectView{ConfigPath: c.Project.ConfigPath, Dir: c.Project.Dir},
		LoadedAt:    c.LoadedAt,
		Services:    []serviceView{},
		Targets:     []targetSummary{},
		Diagnostics: c.Diagnostics,
		Connection:  connectionView{Server: s.cfg.Connection.ServerName},
	}
	if s.cfg.Connection.URL != "" {
		v.Connection.URL = send.RedactURL(s.cfg.Connection.URL)
	}
	if v.Diagnostics == nil {
		v.Diagnostics = []diag.Diagnostic{}
	}
	for _, svc := range c.Services {
		sv := serviceView{
			Name: svc.Name, ID: svc.ID, Title: svc.Info.Title, Version: svc.Info.Version, Loaded: svc.Loaded,
			Document:    docView(svc),
			Servers:     serverViews(svc),
			Diagnostics: []diag.Diagnostic{},
		}
		for _, d := range c.Diagnostics {
			if d.Service == svc.Name {
				sv.Diagnostics = append(sv.Diagnostics, d)
			}
		}
		v.Services = append(v.Services, sv)
	}
	for _, op := range c.Targets() {
		v.Targets = append(v.Targets, summarize(op))
	}
	return v
}

func docView(svc *catalog.Service) documentView {
	d := documentView{Path: svc.File, Format: svc.Format}
	if !svc.ModTime.IsZero() {
		t := svc.ModTime
		d.ModTime = &t
	}
	return d
}

func serverViews(svc *catalog.Service) []serverView {
	out := []serverView{}
	for _, s := range svc.Servers {
		out = append(out, serverView{
			Name: s.Name, Host: send.RedactURL(s.Host), Protocol: s.Protocol, ProtocolVersion: s.ProtocolVersion,
			Description: s.Description, Usable: s.IsNATS(),
		})
	}
	return out
}

func summarize(op *catalog.Operation) targetSummary {
	t := targetSummary{
		Ref:            op.Ref(),
		Service:        op.Service.Name,
		OperationID:    op.ID,
		Action:         op.Action,
		Address:        op.Address(),
		Parameters:     []string{},
		DefaultMode:    string(op.DefaultMode()),
		Stream:         op.Stream,
		Queue:          op.Queue,
		HasReply:       op.Reply != nil,
		Disabled:       op.Disabled(),
		DisabledReason: op.DisabledReason,
		Summary:        op.Summary,
	}
	if op.Channel.Template != nil {
		t.Wildcard = op.Channel.Template.HasWildcard()
		t.Parameters = append(t.Parameters, op.Channel.Template.Params()...)
	}
	for _, m := range op.Modes() {
		t.Modes = append(t.Modes, string(m))
	}
	switch {
	case op.Disabled():
		t.Badge = "disabled"
	case op.Stream != "":
		t.Badge = "jetstream"
	default:
		t.Badge = t.DefaultMode
	}
	return t
}

type operationView struct {
	targetSummary
	Title          string              `json:"title,omitempty"`
	Description    string              `json:"description,omitempty"`
	Tags           []catalog.Tag       `json:"tags"`
	GoSymbol       string              `json:"goSymbol,omitempty"`
	GoAddressConst string              `json:"goAddressConst,omitempty"`
	Target         bool                `json:"target"`
	Pointer        string              `json:"pointer"`
	Channel        channelRef          `json:"channel"`
	Messages       []messageView       `json:"messages"`
	Reply          *replyView          `json:"reply"`
	SameSubject    *sameSubjectView    `json:"sameSubject,omitempty"`
	Parameters     []catalog.Parameter `json:"parameterDetails"`
}

type channelRef struct {
	ID      string  `json:"id"`
	Address *string `json:"address"`
}

type replyView struct {
	Channel  *channelRef   `json:"channel"`
	Messages []messageView `json:"messages"`
}

type messageView struct {
	Key         string        `json:"key"`
	Name        string        `json:"name"`
	Title       string        `json:"title,omitempty"`
	Summary     string        `json:"summary,omitempty"`
	Description string        `json:"description,omitempty"`
	ContentType string        `json:"contentType"`
	Pointer     string        `json:"pointer"`
	Payload     *payload.Tree `json:"payload"`
	Headers     *payload.Tree `json:"headers"`
	Examples    []exampleView `json:"examples"`
	Skeleton    *string       `json:"skeleton"`
	SchemaRefs  []string      `json:"schemaRefs"`
	Operations  []string      `json:"operations"`
}

type exampleView struct {
	Name    string          `json:"name,omitempty"`
	Summary string          `json:"summary,omitempty"`
	Payload json.RawMessage `json:"payload"`
	// Text is the compact JSON that is sent when this example is chosen.
	Text    string          `json:"text"`
	Headers json.RawMessage `json:"headers,omitempty"`
}

func viewMessage(m *catalog.Message) messageView {
	v := messageView{
		Key: m.Key, Name: m.Name, Title: m.Title, Summary: m.Summary, Description: m.Description,
		ContentType: m.ContentType, Pointer: m.Pointer,
		Examples: []exampleView{}, SchemaRefs: append([]string{}, m.SchemaRefs...), Operations: []string{},
	}
	doc := m.Service.Doc
	if m.PayloadPointer != "" {
		v.Payload = payload.SchemaTree(doc, m.PayloadPointer)
		sk := string(payload.Skeleton(doc, m.PayloadPointer).JSON())
		v.Skeleton = &sk
	}
	if m.HeadersPointer != "" {
		v.Headers = payload.SchemaTree(doc, m.HeadersPointer)
	}
	for _, ex := range m.Examples {
		e := exampleView{Name: ex.Name, Summary: ex.Summary, Payload: json.RawMessage("null"), Text: "null"}
		if ex.Payload != nil {
			e.Payload = ex.Payload.JSON()
			e.Text = string(e.Payload)
		}
		if ex.Headers != nil {
			e.Headers = ex.Headers.JSON()
		}
		v.Examples = append(v.Examples, e)
	}
	for _, op := range m.Operations {
		v.Operations = append(v.Operations, op.Ref())
	}
	return v
}

type sameSubjectView struct {
	// Note says these links come from the documents, not from traffic.
	Note           string             `json:"note"`
	Operations     []relatedOperation `json:"operations"`
	PatternMatches []relatedOperation `json:"patternMatches"`
}

type relatedOperation struct {
	Ref          string `json:"ref"`
	Service      string `json:"service"`
	ServiceTitle string `json:"serviceTitle,omitempty"`
	OperationID  string `json:"operationId"`
	Action       string `json:"action"`
	Address      string `json:"address"`
	Queue        string `json:"queue,omitempty"`
}

func related(op *catalog.Operation) relatedOperation {
	return relatedOperation{
		Ref: op.Ref(), Service: op.Service.Name, ServiceTitle: op.Service.Info.Title,
		OperationID: op.ID, Action: op.Action, Address: op.Address(), Queue: op.Queue,
	}
}

// sameSubject lists the operations of other services on an address.
func sameSubject(c *catalog.Catalog, svc *catalog.Service, address *string) *sameSubjectView {
	if address == nil {
		return nil
	}
	v := &sameSubjectView{
		Note:           "Declared in the loaded documents, not observed at run time.",
		Operations:     []relatedOperation{},
		PatternMatches: []relatedOperation{},
	}
	e := c.Subject(*address)
	if e == nil {
		return v
	}
	for _, op := range e.Operations {
		if op.Service != svc {
			v.Operations = append(v.Operations, related(op))
		}
	}
	for _, op := range e.PatternMatches {
		if op.Service != svc {
			v.PatternMatches = append(v.PatternMatches, related(op))
		}
	}
	return v
}

func viewOperation(c *catalog.Catalog, op *catalog.Operation) operationView {
	v := operationView{
		Title: op.Title, Description: op.Description, Tags: op.Tags,
		GoSymbol: op.GoSymbol, GoAddressConst: op.GoAddressConst,
		Target: op.IsTarget(), Pointer: op.Pointer,
		Channel:    channelRef{ID: op.Channel.ID, Address: op.Channel.Address},
		Messages:   []messageView{},
		Parameters: op.Channel.Parameters,
	}
	if v.Tags == nil {
		v.Tags = []catalog.Tag{}
	}
	if v.Parameters == nil {
		v.Parameters = []catalog.Parameter{}
	}
	if op.IsTarget() {
		v.targetSummary = summarize(op)
	} else {
		v.targetSummary = targetSummary{
			Ref: op.Ref(), Service: op.Service.Name, OperationID: op.ID, Action: op.Action,
			Parameters: []string{}, Modes: []string{}, Queue: op.Queue, Stream: op.Stream,
			HasReply: op.Reply != nil, Summary: op.Summary, Badge: "disabled",
			Disabled: true, DisabledReason: "the operation's channel has no address",
		}
	}
	for _, m := range op.Messages {
		v.Messages = append(v.Messages, viewMessage(m))
	}
	if op.Reply != nil {
		rv := &replyView{Messages: []messageView{}}
		if op.Reply.Channel != nil {
			rv.Channel = &channelRef{ID: op.Reply.Channel.ID, Address: op.Reply.Channel.Address}
		}
		for _, m := range op.Reply.Messages {
			rv.Messages = append(rv.Messages, viewMessage(m))
		}
		v.Reply = rv
	}
	v.SameSubject = sameSubject(c, op.Service, op.Channel.Address)
	return v
}
