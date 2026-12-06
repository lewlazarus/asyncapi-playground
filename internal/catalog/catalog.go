// Package catalog loads the generated AsyncAPI documents of a project and
// indexes their services, operations, channels, messages and schemas.
package catalog

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/lewlazarus/asyncapi-playground/internal/diag"
	"github.com/lewlazarus/asyncapi-playground/internal/docnode"
	"github.com/lewlazarus/asyncapi-playground/internal/project"
	"github.com/lewlazarus/asyncapi-playground/internal/subject"
)

// AsyncAPIVersion is the only document version the playground reads.
const AsyncAPIVersion = "3.0.0"

// Mode is how a message is sent.
type Mode string

const (
	ModePublish Mode = "publish"
	ModeRequest Mode = "request"
)

// Catalog is the index of every loaded service.
type Catalog struct {
	Project *project.Project
	// Services are in config order, including services that failed to load.
	Services    []*Service
	Diagnostics []diag.Diagnostic
	LoadedAt    time.Time

	subjects map[string]*Subject
}

// Service is one configured service and, when it loaded, its document.
type Service struct {
	Name string
	// DocPath is the absolute document path; File is the same path relative
	// to the project directory.
	DocPath string
	File    string
	Format  string // "yaml" or "json"
	ModTime time.Time
	// Loaded is false when the document could not be read or is unusable.
	Loaded bool

	Raw []byte
	Doc *docnode.Node

	ID                 string
	Info               Info
	Servers            []*Server
	DefaultContentType string
	Operations         []*Operation // by ID
	Channels           []*Channel   // by key
	Messages           []*Message   // components.messages by key, then inline messages
	Schemas            []*Schema    // components.schemas by key
}

// Info is the document's info object.
type Info struct {
	Title          string   `json:"title"`
	Version        string   `json:"version"`
	Description    string   `json:"description,omitempty"`
	TermsOfService string   `json:"termsOfService,omitempty"`
	Contact        *Contact `json:"contact,omitempty"`
	License        *License `json:"license,omitempty"`
	Tags           []Tag    `json:"tags,omitempty"`
}

type Contact struct {
	Name  string `json:"name,omitempty"`
	URL   string `json:"url,omitempty"`
	Email string `json:"email,omitempty"`
}

type License struct {
	Name string `json:"name"`
	URL  string `json:"url,omitempty"`
}

type Tag struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// Server is one entry of the document's servers.
type Server struct {
	Name            string
	Host            string
	Protocol        string
	ProtocolVersion string
	Pathname        string
	Description     string
}

// IsNATS reports whether the server can be used for sending.
func (s *Server) IsNATS() bool { return s.Protocol == "nats" }

// URL returns the connection URL for the server's host.
func (s *Server) URL() string {
	if strings.Contains(s.Host, "://") {
		return s.Host
	}
	return "nats://" + s.Host
}

// Operation is one entry of the document's operations.
type Operation struct {
	Service *Service
	ID      string
	Action  string // "send" or "receive"
	Pointer string

	Channel  *Channel
	Messages []*Message
	Reply    *Reply

	Queue          string
	Stream         string
	Title          string
	Summary        string
	Description    string
	Tags           []Tag
	GoSymbol       string
	GoAddressConst string

	// DisabledReason is set for targets that are listed but cannot be sent.
	DisabledReason string
}

// Reply is the reply part of a request/reply operation.
type Reply struct {
	Channel  *Channel
	Messages []*Message
}

// Ref returns "<service>.<operationId>".
func (o *Operation) Ref() string { return o.Service.Name + "." + o.ID }

// IsTarget reports whether messages can be addressed to the operation: its
// channel has a concrete address template.
func (o *Operation) IsTarget() bool {
	return o.Channel != nil && o.Channel.Address != nil && o.Channel.Template != nil
}

// Disabled reports whether the target is listed but cannot be sent.
func (o *Operation) Disabled() bool { return o.DisabledReason != "" }

// DefaultMode is request for operations that document a reply, else publish.
func (o *Operation) DefaultMode() Mode {
	if o.Reply != nil && o.Stream == "" {
		return ModeRequest
	}
	return ModePublish
}

// Modes returns the modes the operation can be sent in.
func (o *Operation) Modes() []Mode {
	if o.Stream != "" {
		return []Mode{ModePublish}
	}
	return []Mode{ModePublish, ModeRequest}
}

// Address returns the channel address, or "" for reply channels.
func (o *Operation) Address() string {
	if o.Channel == nil || o.Channel.Address == nil {
		return ""
	}
	return *o.Channel.Address
}

// Channel is one entry of the document's channels.
type Channel struct {
	Service *Service
	ID      string
	Pointer string
	// Address is nil for dynamic reply channels.
	Address *string
	// Template is the parsed address; nil when Address is nil or invalid.
	Template    *subject.Template
	Messages    []*Message
	Parameters  []Parameter
	Title       string
	Summary     string
	Description string
	Operations  []*Operation
}

// Parameter is a channel address parameter.
type Parameter struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// Message is a message definition.
type Message struct {
	Service *Service
	// Key is the components.messages key, or the channel's message key for
	// messages defined inline.
	Key         string
	Name        string
	Title       string
	Summary     string
	Description string
	ContentType string
	Pointer     string
	// PayloadPointer and HeadersPointer locate the schemas in the document;
	// empty when the message has none.
	PayloadPointer string
	HeadersPointer string
	Examples       []Example
	Operations     []*Operation
	// SchemaRefs are the component schemas the payload and headers name directly.
	SchemaRefs []string
}

// IsJSON reports whether the message can be sent by the playground.
func (m *Message) IsJSON() bool { return IsJSONContentType(m.ContentType) }

// Example is one entry of a message's examples.
type Example struct {
	Name    string
	Summary string
	Payload *docnode.Node
	Headers *docnode.Node
}

// Schema is one entry of components.schemas.
type Schema struct {
	Service *Service
	Name    string
	Pointer string
	GoType  string
	// ReferencedByMessages and ReferencedBySchemas list the keys of the
	// messages and schemas that reference this schema directly.
	ReferencedByMessages []string
	ReferencedBySchemas  []string
}

// IsJSONContentType reports whether ct is application/json or */*+json.
func IsJSONContentType(ct string) bool {
	ct = strings.ToLower(strings.TrimSpace(ct))
	if i := strings.IndexByte(ct, ';'); i >= 0 {
		ct = strings.TrimSpace(ct[:i])
	}
	return ct == "application/json" || (strings.Contains(ct, "/") && strings.HasSuffix(ct, "+json"))
}

// Service returns the named service, or nil.
func (c *Catalog) Service(name string) *Service {
	for _, s := range c.Services {
		if s.Name == name {
			return s
		}
	}
	return nil
}

// LoadedServices returns the services whose documents loaded.
func (c *Catalog) LoadedServices() []*Service {
	var out []*Service
	for _, s := range c.Services {
		if s.Loaded {
			out = append(out, s)
		}
	}
	return out
}

// Targets returns every target of every loaded service, services in config
// order and operations by ID.
func (c *Catalog) Targets() []*Operation {
	var out []*Operation
	for _, s := range c.LoadedServices() {
		for _, op := range s.Operations {
			if op.IsTarget() {
				out = append(out, op)
			}
		}
	}
	return out
}

// Operation returns an operation of the service by ID, or nil.
func (s *Service) Operation(id string) *Operation {
	for _, op := range s.Operations {
		if op.ID == id {
			return op
		}
	}
	return nil
}

// Channel returns a channel by key, or nil.
func (s *Service) Channel(id string) *Channel {
	for _, ch := range s.Channels {
		if ch.ID == id {
			return ch
		}
	}
	return nil
}

// Message returns a message by key, or nil.
func (s *Service) Message(key string) *Message {
	for _, m := range s.Messages {
		if m.Key == key {
			return m
		}
	}
	return nil
}

// Schema returns a component schema by name, or nil.
func (s *Service) Schema(name string) *Schema {
	for _, sc := range s.Schemas {
		if sc.Name == name {
			return sc
		}
	}
	return nil
}

// Subject is one non-null address in the subject index.
type Subject struct {
	Address  string
	Template subject.Template
	// Operations are the operations of every service on exactly this address.
	Operations []*Operation
	// PatternMatches are receive operations on other, wildcard addresses that
	// match this address.
	PatternMatches []*Operation
}

// Subjects returns the subject index sorted by address.
func (c *Catalog) Subjects() []*Subject {
	out := make([]*Subject, 0, len(c.subjects))
	for _, s := range c.subjects {
		out = append(out, s)
	}
	slices.SortFunc(out, func(a, b *Subject) int { return cmp.Compare(a.Address, b.Address) })
	return out
}

// Subject returns the index entry for an address, or nil.
func (c *Catalog) Subject(address string) *Subject { return c.subjects[address] }

func (c *Catalog) buildSubjectIndex() {
	c.subjects = map[string]*Subject{}
	for _, s := range c.LoadedServices() {
		for _, op := range s.Operations {
			if !op.IsTarget() {
				continue
			}
			addr := *op.Channel.Address
			e := c.subjects[addr]
			if e == nil {
				e = &Subject{Address: addr, Template: *op.Channel.Template}
				c.subjects[addr] = e
			}
			e.Operations = append(e.Operations, op)
		}
	}
	for _, e := range c.subjects {
		for _, other := range c.subjects {
			if other == e || !other.Template.HasWildcard() || !subject.Overlaps(other.Template, e.Template) {
				continue
			}
			for _, op := range other.Operations {
				if op.Action == "receive" {
					e.PatternMatches = append(e.PatternMatches, op)
				}
			}
		}
		slices.SortStableFunc(e.PatternMatches, func(a, b *Operation) int {
			return cmp.Or(cmp.Compare(serviceIndex(c, a.Service), serviceIndex(c, b.Service)), cmp.Compare(a.ID, b.ID))
		})
	}
}

func serviceIndex(c *Catalog, s *Service) int {
	return slices.Index(c.Services, s)
}
