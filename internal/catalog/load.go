package catalog

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/lewlazarus/asyncapi-playground/internal/diag"
	"github.com/lewlazarus/asyncapi-playground/internal/docnode"
	"github.com/lewlazarus/asyncapi-playground/internal/project"
	"github.com/lewlazarus/asyncapi-playground/internal/subject"
)

// LoadProject reads the config and every service document. The catalog is
// nil only when the config itself could not be used.
func LoadProject(opts project.Options) (*Catalog, []diag.Diagnostic) {
	p, ds := project.Load(opts)
	if p == nil {
		diag.Sort(ds)
		return nil, ds
	}
	c := Load(p)
	c.Diagnostics = append(ds, c.Diagnostics...)
	diag.Sort(c.Diagnostics)
	return c, c.Diagnostics
}

// Load reads the documents of every project service. Problems in one service
// never stop the others from loading.
func Load(p *project.Project) *Catalog {
	c := &Catalog{Project: p, LoadedAt: time.Now()}
	for _, ps := range p.Services {
		l := &loader{svc: &Service{Name: ps.Name, DocPath: ps.DocPath, File: p.Rel(ps.DocPath)}}
		l.load()
		c.Services = append(c.Services, l.svc)
		c.Diagnostics = append(c.Diagnostics, l.ds...)
	}
	c.buildSubjectIndex()
	diag.Sort(c.Diagnostics)
	return c
}

type loader struct {
	svc *Service
	ds  []diag.Diagnostic

	channels map[string]*Channel // by pointer
	messages map[string]*Message // by pointer
	external map[string]bool     // pointers of $refs that leave the document
}

func (l *loader) add(code string, n *docnode.Node, ptr, format string, args ...any) {
	d := diag.New(code, format, args...)
	d.File = l.svc.File
	d.Service = l.svc.Name
	d.Pointer = ptr
	if n != nil {
		d.Line, d.Column = n.Line, n.Column
	}
	l.ds = append(l.ds, d)
}

func (l *loader) load() {
	s := l.svc
	info, err := os.Stat(s.DocPath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			l.add(diag.DocumentNotFound, nil, "", "document for service %q not found", s.Name)
		} else {
			l.add(diag.DocumentNotFound, nil, "", "document for service %q not readable: %v", s.Name, err)
		}
		l.ds[len(l.ds)-1].Hint = `run "asyncapi-gen generate"`
		return
	}
	s.ModTime = info.ModTime()
	raw, err := os.ReadFile(s.DocPath)
	if err != nil {
		l.add(diag.DocumentNotFound, nil, "", "document for service %q not readable: %v", s.Name, err)
		return
	}
	s.Raw = raw
	switch strings.ToLower(filepath.Ext(s.DocPath)) {
	case ".json":
		s.Format = "json"
		s.Doc, err = docnode.ParseJSON(raw)
	default:
		s.Format = "yaml"
		s.Doc, err = docnode.ParseYAML(raw)
	}
	if err != nil {
		var se *docnode.SyntaxError
		d := &docnode.Node{}
		if errors.As(err, &se) {
			d.Line, d.Column = se.Line, se.Column
		}
		l.add(diag.DocumentMalformed, d, "", "cannot parse document: %v", err)
		return
	}
	doc := s.Doc
	if doc.Kind != docnode.Object {
		l.add(diag.DocumentMalformed, doc, "", "document must be an object")
		return
	}
	v := doc.Get("asyncapi")
	if ver, ok := v.Str(); !ok || ver != AsyncAPIVersion {
		got := "missing"
		if v != nil {
			got = fmt.Sprintf("%q", v.Scalar)
		}
		l.add(diag.AsyncAPIVersion, v, "/asyncapi", "unsupported asyncapi version %s; only %s is supported", got, AsyncAPIVersion)
		return
	}

	l.channels = map[string]*Channel{}
	l.messages = map[string]*Message{}
	l.external = map[string]bool{}
	l.checkRefs()

	s.ID = doc.Get("id").StringOr("")
	s.DefaultContentType = doc.Get("defaultContentType").StringOr("")
	l.loadInfo()
	l.loadServers()
	l.loadSchemas()
	l.loadComponentMessages()
	l.loadChannels()
	l.loadOperations()
	l.linkSchemaRefs()
	s.Loaded = true
}

// checkRefs reports every $ref that does not point inside the document.
func (l *loader) checkRefs() {
	l.svc.Doc.Walk(func(ptr string, n *docnode.Node) {
		ref := n.Get("$ref")
		if ref == nil {
			return
		}
		r, ok := ref.Str()
		if !ok {
			l.add(diag.DocumentMalformed, ref, ptr+"/$ref", "$ref must be a string")
			l.external[ptr] = true
			return
		}
		if !strings.HasPrefix(r, "#") {
			l.add(diag.ExternalRef, ref, ptr+"/$ref", "$ref %q points outside the document; only refs inside the document are resolved", r)
			l.external[ptr] = true
			return
		}
		if l.svc.Doc.Lookup(r[1:]) == nil {
			l.add(diag.DocumentMalformed, ref, ptr+"/$ref", "$ref %q does not resolve", r)
			l.external[ptr] = true
		}
	})
}

// resolve follows $ref chains starting at the node at ptr. It returns the
// target node and its pointer, or nil when a ref is broken (already reported).
func (l *loader) resolve(ptr string) (*docnode.Node, string) {
	n := l.svc.Doc.Lookup(ptr)
	for range 32 {
		if n == nil {
			return nil, ""
		}
		ref := n.Get("$ref")
		if ref == nil {
			return n, ptr
		}
		if l.external[ptr] {
			return nil, ""
		}
		r, _ := ref.Str()
		ptr = r[1:]
		n = l.svc.Doc.Lookup(ptr)
	}
	return nil, ""
}

func (l *loader) object(ptr string, required bool) *docnode.Node {
	n := l.svc.Doc.Lookup(ptr)
	if n == nil {
		if required {
			parent := l.svc.Doc.Lookup(ptr[:strings.LastIndexByte(ptr, '/')])
			l.add(diag.DocumentMalformed, parent, ptr, "missing %s", ptr)
		}
		return nil
	}
	if n.Kind != docnode.Object {
		l.add(diag.DocumentMalformed, n, ptr, "%s must be an object, got %s", ptr, n.Kind)
		return nil
	}
	return n
}

func (l *loader) str(n *docnode.Node, ptr, key string) string {
	v := n.Get(key)
	if v == nil {
		return ""
	}
	s, ok := v.Str()
	if !ok {
		l.add(diag.DocumentMalformed, v, ptr+"/"+docnode.EscapeToken(key), "%s must be a string, got %s", key, v.Kind)
	}
	return s
}

func (l *loader) tags(n *docnode.Node, ptr string) []Tag {
	v := n.Get("tags")
	if v == nil {
		return nil
	}
	if v.Kind != docnode.Array {
		l.add(diag.DocumentMalformed, v, ptr+"/tags", "tags must be an array")
		return nil
	}
	var out []Tag
	for i, t := range v.Items {
		tp := fmt.Sprintf("%s/tags/%d", ptr, i)
		if t.Kind != docnode.Object {
			l.add(diag.DocumentMalformed, t, tp, "tag must be an object")
			continue
		}
		out = append(out, Tag{Name: l.str(t, tp, "name"), Description: l.str(t, tp, "description")})
	}
	return out
}

func (l *loader) loadInfo() {
	n := l.object("/info", true)
	if n == nil {
		return
	}
	in := &l.svc.Info
	in.Title = l.str(n, "/info", "title")
	in.Version = l.str(n, "/info", "version")
	in.Description = l.str(n, "/info", "description")
	in.TermsOfService = l.str(n, "/info", "termsOfService")
	if c := l.object("/info/contact", false); c != nil {
		in.Contact = &Contact{Name: l.str(c, "/info/contact", "name"), URL: l.str(c, "/info/contact", "url"), Email: l.str(c, "/info/contact", "email")}
	}
	if lc := l.object("/info/license", false); lc != nil {
		in.License = &License{Name: l.str(lc, "/info/license", "name"), URL: l.str(lc, "/info/license", "url")}
	}
	in.Tags = l.tags(n, "/info")
}

func (l *loader) loadServers() {
	servers := l.object("/servers", false)
	if servers == nil {
		return
	}
	for _, f := range servers.Fields {
		ptr := docnode.Pointer("servers", f.Key)
		n := l.object(ptr, false)
		if n == nil {
			continue
		}
		srv := &Server{
			Name:            f.Key,
			Host:            l.str(n, ptr, "host"),
			Protocol:        l.str(n, ptr, "protocol"),
			ProtocolVersion: l.str(n, ptr, "protocolVersion"),
			Pathname:        l.str(n, ptr, "pathname"),
			Description:     l.str(n, ptr, "description"),
		}
		if srv.Host == "" {
			l.add(diag.DocumentMalformed, n, ptr, "server %q has no host", f.Key)
		}
		if !srv.IsNATS() {
			l.add(diag.ServerNotNATS, n.Get("protocol"), ptr+"/protocol", "server %q uses protocol %q; only nats servers can be used for sending", f.Key, srv.Protocol)
		}
		l.svc.Servers = append(l.svc.Servers, srv)
	}
}

func (l *loader) loadSchemas() {
	schemas := l.object("/components/schemas", false)
	if schemas == nil {
		return
	}
	for _, f := range sortedFields(schemas) {
		ptr := docnode.Pointer("components", "schemas", f.Key)
		l.svc.Schemas = append(l.svc.Schemas, &Schema{
			Service: l.svc,
			Name:    f.Key,
			Pointer: ptr,
			GoType:  f.Value.Get("x-go-type").StringOr(""),
		})
	}
}

func (l *loader) loadComponentMessages() {
	msgs := l.object("/components/messages", false)
	if msgs == nil {
		return
	}
	for _, f := range sortedFields(msgs) {
		ptr := docnode.Pointer("components", "messages", f.Key)
		l.message(ptr, f.Key)
	}
}

// message returns the message at ptr (following refs), creating it on first use.
func (l *loader) message(ptr, key string) *Message {
	n, at := l.resolve(ptr)
	if n == nil {
		return nil
	}
	if m := l.messages[at]; m != nil {
		return m
	}
	if n.Kind != docnode.Object {
		l.add(diag.DocumentMalformed, n, at, "message must be an object")
		return nil
	}
	m := &Message{
		Service:     l.svc,
		Key:         key,
		Name:        l.str(n, at, "name"),
		Title:       l.str(n, at, "title"),
		Summary:     l.str(n, at, "summary"),
		Description: l.str(n, at, "description"),
		ContentType: l.str(n, at, "contentType"),
		Pointer:     at,
	}
	if strings.HasPrefix(at, "/components/messages/") {
		m.Key = docnode.UnescapeToken(strings.TrimPrefix(at, "/components/messages/"))
	}
	if m.Name == "" {
		m.Name = m.Key
	}
	if m.ContentType == "" {
		m.ContentType = l.svc.DefaultContentType
	}
	if m.ContentType == "" {
		m.ContentType = "application/json"
	}
	if p := n.Get("payload"); p != nil {
		m.PayloadPointer = at + "/payload"
		if p.Has("schemaFormat") {
			l.add(diag.DocumentMalformed, p, m.PayloadPointer, "multi-format schemas are not supported; the payload must be a JSON Schema")
			m.PayloadPointer = ""
		}
	}
	if n.Has("headers") {
		m.HeadersPointer = at + "/headers"
	}
	if ex := n.Get("examples"); ex != nil {
		if ex.Kind != docnode.Array {
			l.add(diag.DocumentMalformed, ex, at+"/examples", "examples must be an array")
		} else {
			for i, e := range ex.Items {
				ep := fmt.Sprintf("%s/examples/%d", at, i)
				if e.Kind != docnode.Object {
					l.add(diag.DocumentMalformed, e, ep, "example must be an object")
					continue
				}
				m.Examples = append(m.Examples, Example{
					Name:    l.str(e, ep, "name"),
					Summary: l.str(e, ep, "summary"),
					Payload: e.Get("payload"),
					Headers: e.Get("headers"),
				})
			}
		}
	}
	l.messages[at] = m
	l.svc.Messages = append(l.svc.Messages, m)
	return m
}

func (l *loader) loadChannels() {
	chans := l.object("/channels", false)
	if chans == nil {
		return
	}
	for _, f := range sortedFields(chans) {
		ptr := docnode.Pointer("channels", f.Key)
		n := l.object(ptr, false)
		if n == nil {
			continue
		}
		ch := &Channel{
			Service:     l.svc,
			ID:          f.Key,
			Pointer:     ptr,
			Title:       l.str(n, ptr, "title"),
			Summary:     l.str(n, ptr, "summary"),
			Description: l.str(n, ptr, "description"),
		}
		if a := n.Get("address"); a != nil && a.Kind != docnode.Null {
			addr, ok := a.Str()
			if !ok {
				l.add(diag.DocumentMalformed, a, ptr+"/address", "address must be a string or null")
			} else {
				ch.Address = &addr
				tpl, err := subject.NATS.Parse(addr)
				if err != nil {
					l.add(diag.DocumentMalformed, a, ptr+"/address", "invalid address: %v", err)
				} else {
					ch.Template = &tpl
				}
			}
		}
		if msgs := l.object(ptr+"/messages", false); msgs != nil {
			for _, mf := range msgs.Fields {
				if m := l.message(ptr+"/messages/"+docnode.EscapeToken(mf.Key), mf.Key); m != nil {
					ch.Messages = append(ch.Messages, m)
				}
			}
		}
		if params := l.object(ptr+"/parameters", false); params != nil {
			for _, pf := range params.Fields {
				pp := ptr + "/parameters/" + docnode.EscapeToken(pf.Key)
				pn, _ := l.resolve(pp)
				p := Parameter{Name: pf.Key}
				if pn != nil && pn.Kind == docnode.Object {
					p.Description = l.str(pn, pp, "description")
				}
				ch.Parameters = append(ch.Parameters, p)
			}
		}
		if ch.Template != nil {
			for _, name := range ch.Template.Params() {
				if !slices.ContainsFunc(ch.Parameters, func(p Parameter) bool { return p.Name == name }) {
					ch.Parameters = append(ch.Parameters, Parameter{Name: name})
				}
			}
		}
		l.channels[ptr] = ch
		l.svc.Channels = append(l.svc.Channels, ch)
	}
}

func (l *loader) channelRef(n *docnode.Node, ptr string) *Channel {
	if n.Get("channel") == nil {
		l.add(diag.DocumentMalformed, n, ptr, "missing channel")
		return nil
	}
	_, at := l.resolve(ptr + "/channel")
	if at == "" {
		return nil
	}
	ch := l.channels[at]
	if ch == nil {
		l.add(diag.DocumentMalformed, n.Get("channel"), ptr+"/channel", "channel must reference an entry of channels")
	}
	return ch
}

func (l *loader) messageRefs(n *docnode.Node, ptr string) []*Message {
	v := n.Get("messages")
	if v == nil {
		return nil
	}
	if v.Kind != docnode.Array {
		l.add(diag.DocumentMalformed, v, ptr+"/messages", "messages must be an array")
		return nil
	}
	var out []*Message
	for i := range v.Items {
		if m := l.message(fmt.Sprintf("%s/messages/%d", ptr, i), ""); m != nil {
			out = append(out, m)
		}
	}
	return out
}

func (l *loader) loadOperations() {
	ops := l.object("/operations", false)
	if ops == nil {
		return
	}
	for _, f := range sortedFields(ops) {
		ptr := docnode.Pointer("operations", f.Key)
		n := l.object(ptr, false)
		if n == nil {
			continue
		}
		op := &Operation{
			Service:        l.svc,
			ID:             f.Key,
			Pointer:        ptr,
			Action:         l.str(n, ptr, "action"),
			Title:          l.str(n, ptr, "title"),
			Summary:        l.str(n, ptr, "summary"),
			Description:    l.str(n, ptr, "description"),
			Tags:           l.tags(n, ptr),
			GoSymbol:       l.str(n, ptr, "x-go-symbol"),
			GoAddressConst: l.str(n, ptr, "x-go-address-const"),
		}
		if op.Action != "send" && op.Action != "receive" {
			l.add(diag.DocumentMalformed, n, ptr+"/action", `operation %q: action must be "send" or "receive"`, f.Key)
			continue
		}
		op.Channel = l.channelRef(n, ptr)
		if op.Channel == nil {
			continue
		}
		op.Messages = l.messageRefs(n, ptr)
		if len(op.Messages) == 0 {
			op.Messages = op.Channel.Messages
		}
		if r := l.object(ptr+"/reply", false); r != nil {
			op.Reply = &Reply{Messages: l.messageRefs(r, ptr+"/reply")}
			if r.Has("channel") {
				op.Reply.Channel = l.channelRef(r, ptr+"/reply")
			}
			if len(op.Reply.Messages) == 0 && op.Reply.Channel != nil {
				op.Reply.Messages = op.Reply.Channel.Messages
			}
		}
		if q := n.Lookup("/bindings/nats/queue"); q != nil {
			op.Queue = q.StringOr("")
		}
		if js := n.Get("x-nats-jetstream"); js != nil {
			op.Stream = js.Get("stream").StringOr("")
			if op.Stream == "" {
				l.add(diag.DocumentMalformed, js, ptr+"/x-nats-jetstream/stream", "x-nats-jetstream needs a stream name")
			}
		}
		if op.IsTarget() {
			for _, m := range op.Messages {
				if !m.IsJSON() {
					op.DisabledReason = fmt.Sprintf("message %s has content type %s; only JSON can be sent", m.Name, m.ContentType)
					l.add(diag.NonJSONContentType, n, ptr, "operation %q is disabled: %s", f.Key, op.DisabledReason)
					break
				}
			}
			if op.DisabledReason == "" && len(op.Messages) == 0 {
				op.DisabledReason = "the operation documents no messages"
			}
		}
		op.Channel.Operations = append(op.Channel.Operations, op)
		for _, m := range op.Messages {
			m.Operations = append(m.Operations, op)
		}
		if op.Reply != nil {
			for _, m := range op.Reply.Messages {
				if !slices.Contains(m.Operations, op) {
					m.Operations = append(m.Operations, op)
				}
			}
		}
		l.svc.Operations = append(l.svc.Operations, op)
	}
}

const schemaRefPrefix = "#/components/schemas/"

// linkSchemaRefs records which messages and schemas reference each component
// schema directly.
func (l *loader) linkSchemaRefs() {
	refsIn := func(ptr string) []string {
		var names []string
		l.svc.Doc.Lookup(ptr).Walk(func(_ string, n *docnode.Node) {
			if r, ok := n.Get("$ref").Str(); ok && strings.HasPrefix(r, schemaRefPrefix) {
				name := docnode.UnescapeToken(strings.TrimPrefix(r, schemaRefPrefix))
				if !strings.Contains(name, "/") && !slices.Contains(names, name) {
					names = append(names, name)
				}
			}
		})
		return names
	}
	for _, m := range l.svc.Messages {
		for _, p := range []string{m.PayloadPointer, m.HeadersPointer} {
			if p == "" {
				continue
			}
			for _, name := range refsIn(p) {
				if !slices.Contains(m.SchemaRefs, name) {
					m.SchemaRefs = append(m.SchemaRefs, name)
				}
				if sc := l.svc.Schema(name); sc != nil && !slices.Contains(sc.ReferencedByMessages, m.Key) {
					sc.ReferencedByMessages = append(sc.ReferencedByMessages, m.Key)
				}
			}
		}
	}
	for _, from := range l.svc.Schemas {
		for _, name := range refsIn(from.Pointer) {
			if sc := l.svc.Schema(name); sc != nil && sc != from {
				sc.ReferencedBySchemas = append(sc.ReferencedBySchemas, from.Name)
			}
		}
	}
	for _, sc := range l.svc.Schemas {
		slices.Sort(sc.ReferencedByMessages)
		slices.Sort(sc.ReferencedBySchemas)
	}
}

func sortedFields(n *docnode.Node) []docnode.Field {
	out := slices.Clone(n.Fields)
	slices.SortFunc(out, func(a, b docnode.Field) int { return cmp.Compare(a.Key, b.Key) })
	return out
}
