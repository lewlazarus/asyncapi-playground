// Package send runs the broker-agnostic send pipeline: resolve the target and
// subject, pick the payload, validate headers and payload, pick the server,
// hand the message to a Sender, and check the reply.
package send

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/lewlazarus/asyncapi-playground/internal/catalog"
	"github.com/lewlazarus/asyncapi-playground/internal/diag"
	"github.com/lewlazarus/asyncapi-playground/internal/payload"
	"github.com/lewlazarus/asyncapi-playground/internal/subject"
)

const (
	DefaultTimeout = 5 * time.Second
	MaxTimeout     = 60 * time.Second
)

// Request is one message for a Sender.
type Request struct {
	// URL is the broker URL to send through.
	URL     string
	Subject string
	Headers map[string][]string
	Payload []byte
	Timeout time.Duration
	// Stream, when set, asks for a JetStream publish with acknowledgement.
	Stream string
	MsgID  string
}

// Ack is a JetStream publish acknowledgement.
type Ack struct {
	Stream    string `json:"stream"`
	Sequence  uint64 `json:"sequence"`
	Duplicate bool   `json:"duplicate"`
}

// Reply is the answer to a request.
type Reply struct {
	Headers map[string][]string
	Body    []byte
}

// Sender talks to the broker. Errors should be *diag.Error values carrying
// the broker diagnostic.
type Sender interface {
	// Publish sends without waiting for a reply. The Ack is zero for a Core
	// publish.
	Publish(ctx context.Context, r Request) (Ack, error)
	Request(ctx context.Context, r Request) (Reply, error)
}

// Input is a validate or send request. Pointer fields are optional.
type Input struct {
	Target    string              `json:"target"`
	Params    map[string]string   `json:"params"`
	Subject   *string             `json:"subject"`
	Headers   map[string][]string `json:"headers"`
	Message   *string             `json:"message"`
	Example   *int                `json:"example"`
	Mode      *string             `json:"mode"`
	Payload   *string             `json:"payload"`
	Force     bool                `json:"force"`
	TimeoutMs *int                `json:"timeoutMs"`
	Core      bool                `json:"core"`
	MsgID     *string             `json:"msgId"`
}

// Status classifies how a call ended.
type Status int

const (
	// StatusOK means the call completed; diagnostics hold the outcome.
	StatusOK Status = iota
	// StatusInvalid means the input was rejected before anything was sent.
	StatusInvalid
	// StatusNotFound means the target does not exist.
	StatusNotFound
	// StatusBroker means the broker reported an error.
	StatusBroker
)

// Connection decides which broker URL a target uses.
type Connection struct {
	// ServerName picks a named server from the target's document.
	ServerName string
	// URL replaces the documents' servers entirely.
	URL string
}

// Pipeline sends messages to the targets of one catalog.
type Pipeline struct {
	Catalog    *catalog.Catalog
	Validator  *payload.Validator
	Sender     Sender
	Connection Connection
}

// Validation is the outcome of checking an input without sending it.
type Validation struct {
	Target  string `json:"target"`
	Mode    string `json:"mode"`
	Subject string `json:"subject,omitempty"`
	Message string `json:"message,omitempty"`
	// Payload is the payload text that would be sent.
	Payload     *string           `json:"payload"`
	Valid       bool              `json:"valid"`
	Diagnostics []diag.Diagnostic `json:"diagnostics"`
}

// Result is the outcome of a send.
type Result struct {
	Target    string              `json:"target"`
	Mode      string              `json:"mode"`
	Server    string              `json:"server"`
	Subject   string              `json:"subject"`
	Message   string              `json:"message"`
	Validated bool                `json:"validated"`
	Forced    bool                `json:"forced,omitempty"`
	Headers   map[string][]string `json:"headers"`
	Payload   json.RawMessage     `json:"payload"`
	Size      int                 `json:"size"`
	LatencyMs float64             `json:"latencyMs"`
	// Note explains what success means for this mode.
	Note        string            `json:"note,omitempty"`
	Ack         *Ack              `json:"ack"`
	Reply       *ReplyResult      `json:"reply"`
	Diagnostics []diag.Diagnostic `json:"diagnostics"`
}

// ReplyResult is a received reply and its check against the reply messages.
type ReplyResult struct {
	Headers map[string][]string `json:"headers"`
	Body    json.RawMessage     `json:"body"`
	Size    int                 `json:"size"`
	Message *string             `json:"message"`
	// Valid is nil when the operation documents no reply messages.
	Valid  *bool            `json:"valid"`
	Errors []diag.PathError `json:"errors"`
}

// prepared is an input that passed (or was forced past) validation.
type prepared struct {
	op        *catalog.Operation
	mode      catalog.Mode
	jetstream bool
	subject   string
	message   *catalog.Message
	payload   []byte
	headers   map[string][]string
	valid     bool
	forced    bool
	timeout   time.Duration
	diags     []diag.Diagnostic
}

// fail is an input problem that ends the call.
type fail struct {
	status Status
	diags  []diag.Diagnostic
}

func (p *Pipeline) prepare(in Input, stopAfterSubject bool) (*prepared, *fail) {
	op, d := p.Catalog.LookupTarget(in.Target)
	if d != nil {
		st := StatusInvalid
		if d.Code == diag.UnknownRef {
			st = StatusNotFound
		}
		return nil, &fail{status: st, diags: []diag.Diagnostic{*d}}
	}
	ref := op.Ref()
	failWith := func(ds ...diag.Diagnostic) *fail {
		for i := range ds {
			ds[i].Target = ref
		}
		return &fail{status: StatusInvalid, diags: ds}
	}
	if op.Disabled() {
		d := diag.New(diag.NonJSONContentType, "target %s is disabled: %s", ref, op.DisabledReason)
		d.Severity = diag.SeverityError
		return nil, failWith(d)
	}

	pr := &prepared{op: op, mode: op.DefaultMode(), timeout: DefaultTimeout}
	if in.Mode != nil {
		switch m := catalog.Mode(*in.Mode); m {
		case catalog.ModePublish, catalog.ModeRequest:
			pr.mode = m
		default:
			return nil, failWith(inputError(`mode must be "publish" or "request", got %q`, *in.Mode))
		}
	}
	if pr.mode == catalog.ModeRequest && op.Stream != "" {
		d := diag.New(diag.RequestOnStream, "%s publishes to JetStream stream %s; request mode is not available", ref, op.Stream)
		d.Hint = "send it in publish mode"
		return nil, failWith(d)
	}
	pr.jetstream = pr.mode == catalog.ModePublish && op.Stream != "" && !in.Core
	if in.TimeoutMs != nil {
		switch t := time.Duration(*in.TimeoutMs) * time.Millisecond; {
		case t <= 0:
		case t > MaxTimeout:
			pr.timeout = MaxTimeout
		default:
			pr.timeout = t
		}
	}

	concrete := ""
	if in.Subject != nil {
		concrete = *in.Subject
	}
	subj, ds := subject.Resolve(subject.NATS, *op.Channel.Template, in.Params, concrete)
	pr.subject = subj
	if len(ds) > 0 && stopAfterSubject {
		return nil, failWith(ds...)
	}
	pr.diags = append(pr.diags, ds...)

	pr.message, d = chooseMessage(op, in.Message)
	if d != nil {
		return nil, failWith(append(pr.diags, *d)...)
	}

	var text string
	switch {
	case in.Payload != nil:
		text = *in.Payload
	case len(pr.message.Examples) > 0 || in.Example != nil:
		i := 0
		if in.Example != nil {
			i = *in.Example
		}
		if i < 0 || i >= len(pr.message.Examples) {
			return nil, failWith(append(pr.diags, inputError("message %s has %d examples; example %d does not exist", pr.message.Name, len(pr.message.Examples), i))...)
		}
		text = string(pr.message.Examples[i].Payload.JSON())
	case pr.message.PayloadPointer != "":
		text = string(payload.Skeleton(op.Service.Doc, pr.message.PayloadPointer).JSON())
	default:
		text = "null"
	}
	pr.payload = []byte(text)
	pr.headers = in.Headers
	if pr.headers == nil {
		pr.headers = map[string][]string{}
	}

	pr.valid = true
	var check []diag.Diagnostic
	body, pd := payload.ParseJSON(text)
	if pd != nil {
		check = append(check, *pd)
	} else if pr.message.PayloadPointer != "" {
		errs, err := p.Validator.Check(op.Service, pr.message.PayloadPointer, body)
		if err != nil {
			return nil, failWith(append(pr.diags, internalError(err))...)
		}
		if len(errs) > 0 {
			d := diag.New(diag.PayloadInvalid, "payload does not match message %s", pr.message.Name)
			d.Errors = errs
			check = append(check, d)
		}
	}
	if pr.message.HeadersPointer != "" {
		errs, err := p.Validator.Check(op.Service, pr.message.HeadersPointer, payload.HeadersObject(pr.headers))
		if err != nil {
			return nil, failWith(append(pr.diags, internalError(err))...)
		}
		if len(errs) > 0 {
			d := diag.New(diag.HeadersInvalid, "headers do not match the headers of message %s", pr.message.Name)
			d.Errors = errs
			check = append(check, d)
		}
	}
	if len(check) > 0 {
		pr.valid = false
		if in.Force {
			pr.forced = true
			for i := range check {
				check[i].Severity = diag.SeverityWarning
			}
		}
	}
	pr.diags = append(pr.diags, check...)
	for i := range pr.diags {
		pr.diags[i].Target = ref
	}
	return pr, nil
}

func chooseMessage(op *catalog.Operation, name *string) (*catalog.Message, *diag.Diagnostic) {
	names := make([]string, len(op.Messages))
	for i, m := range op.Messages {
		names[i] = m.Name
	}
	if name == nil || *name == "" {
		if len(op.Messages) == 1 {
			return op.Messages[0], nil
		}
		d := diag.New(diag.MessageNotChosen, "%s has several messages; choose one", op.Ref())
		d.Hint = "messages: " + strings.Join(names, ", ")
		return nil, &d
	}
	if i := slices.Index(names, *name); i >= 0 {
		return op.Messages[i], nil
	}
	d := diag.New(diag.MessageNotChosen, "%s has no message %q", op.Ref(), *name)
	d.Hint = "messages: " + strings.Join(names, ", ")
	return nil, &d
}

// inputError reports a malformed request field. It has no code because it is
// a usage error, not a documented diagnostic.
func inputError(format string, args ...any) diag.Diagnostic {
	return diag.Diagnostic{Severity: diag.SeverityError, Message: fmt.Sprintf(format, args...)}
}

func internalError(err error) diag.Diagnostic {
	return diag.Diagnostic{Severity: diag.SeverityError, Message: "internal error: " + err.Error()}
}

func modeName(pr *prepared) string {
	if pr.jetstream {
		return "jetstream"
	}
	return string(pr.mode)
}

// Validate checks an input without sending it.
func (p *Pipeline) Validate(in Input) (Validation, Status, []diag.Diagnostic) {
	pr, f := p.prepare(in, false)
	if f != nil {
		return Validation{}, f.status, f.diags
	}
	text := string(pr.payload)
	v := Validation{
		Target:      pr.op.Ref(),
		Mode:        modeName(pr),
		Subject:     pr.subject,
		Message:     pr.message.Name,
		Payload:     &text,
		Valid:       !diag.HasErrors(pr.diags) && pr.valid,
		Diagnostics: pr.diags,
	}
	if v.Diagnostics == nil {
		v.Diagnostics = []diag.Diagnostic{}
	}
	return v, StatusOK, nil
}

// Send validates the input and, when it passes (or force is set), sends it.
// A non-OK status comes with the diagnostics that ended the call.
func (p *Pipeline) Send(ctx context.Context, in Input) (Result, Status, []diag.Diagnostic) {
	pr, f := p.prepare(in, true)
	if f != nil {
		return Result{}, f.status, f.diags
	}
	if diag.HasErrors(pr.diags) {
		return Result{}, StatusInvalid, pr.diags
	}
	ref := pr.op.Ref()
	srvName, url, d := p.server(pr.op)
	if d != nil {
		d.Target = ref
		return Result{}, StatusInvalid, []diag.Diagnostic{*d}
	}

	res := Result{
		Target:      ref,
		Mode:        modeName(pr),
		Server:      srvName,
		Subject:     pr.subject,
		Message:     pr.message.Name,
		Validated:   pr.valid,
		Forced:      pr.forced,
		Headers:     pr.headers,
		Payload:     rawOrString(pr.payload),
		Size:        len(pr.payload),
		Diagnostics: pr.diags,
	}
	req := Request{URL: url, Subject: pr.subject, Headers: pr.headers, Payload: pr.payload, Timeout: pr.timeout}
	if pr.jetstream {
		req.Stream = pr.op.Stream
		if in.MsgID != nil {
			req.MsgID = *in.MsgID
		}
	}

	ctx, cancel := context.WithTimeout(ctx, pr.timeout)
	defer cancel()
	start := time.Now()
	var err error
	switch {
	case pr.mode == catalog.ModeRequest:
		var reply Reply
		reply, err = p.Sender.Request(ctx, req)
		if err == nil {
			res.Reply, err = p.checkReply(pr.op, reply, &res)
		}
	case pr.jetstream:
		var ack Ack
		ack, err = p.Sender.Publish(ctx, req)
		if err == nil {
			res.Ack = &ack
			res.Note = "The JetStream server stored the message and acknowledged it."
			if ack.Stream != pr.op.Stream {
				d := diag.New(diag.NATSStreamMismatch, "the message was stored in stream %s, but the document names stream %s", ack.Stream, pr.op.Stream)
				d.Target = ref
				res.Diagnostics = append(res.Diagnostics, d)
			}
		}
	default:
		_, err = p.Sender.Publish(ctx, req)
		res.Note = "Core NATS publish: the server accepted the message. Delivery to subscribers is not confirmed."
		if pr.op.Reply != nil {
			res.Note += " No reply subject was set, so any reply is dropped."
		}
	}
	res.LatencyMs = float64(time.Since(start).Microseconds()) / 1000
	if err != nil {
		d := brokerDiagnostic(err)
		d.Target = ref
		return Result{}, StatusBroker, append(pr.diags, d)
	}
	if res.Diagnostics == nil {
		res.Diagnostics = []diag.Diagnostic{}
	}
	return res, StatusOK, nil
}

func (p *Pipeline) checkReply(op *catalog.Operation, reply Reply, res *Result) (*ReplyResult, error) {
	rr := &ReplyResult{Headers: reply.Headers, Body: rawOrString(reply.Body), Size: len(reply.Body), Errors: []diag.PathError{}}
	if rr.Headers == nil {
		rr.Headers = map[string][]string{}
	}
	if op.Reply == nil || len(op.Reply.Messages) == 0 {
		d := diag.New(diag.ReplyUnchecked, "reply not checked: %s documents no reply messages", op.Ref())
		d.Target = op.Ref()
		res.Diagnostics = append(res.Diagnostics, d)
		return rr, nil
	}
	m, err := p.Validator.MatchReply(op.Reply.Messages, reply.Body, reply.Headers)
	if err != nil {
		return nil, err
	}
	valid := m.Message != nil
	rr.Valid = &valid
	if valid {
		rr.Message = &m.Message.Name
		return rr, nil
	}
	rr.Errors = m.Errors
	names := make([]string, len(op.Reply.Messages))
	for i, rm := range op.Reply.Messages {
		names[i] = rm.Name
	}
	d := diag.New(diag.ReplyInvalid, "reply matches no reply message (%s)", strings.Join(names, ", "))
	d.Target = op.Ref()
	d.Errors = m.Errors
	res.Diagnostics = append(res.Diagnostics, d)
	return rr, nil
}

// server picks the broker for an operation: the URL override, else the named
// server, else the first NATS server of the document. The name is what results
// show; URLs never include user info.
func (p *Pipeline) server(op *catalog.Operation) (string, string, *diag.Diagnostic) {
	if p.Connection.URL != "" {
		return RedactURL(p.Connection.URL), p.Connection.URL, nil
	}
	svc := op.Service
	if name := p.Connection.ServerName; name != "" {
		for _, s := range svc.Servers {
			if s.Name == name {
				if !s.IsNATS() {
					d := diag.New(diag.NoServer, "server %q of service %s uses protocol %q, not nats", name, svc.Name, s.Protocol)
					return "", "", &d
				}
				return s.Name, s.URL(), nil
			}
		}
		d := diag.New(diag.NoServer, "service %s has no server named %q", svc.Name, name)
		d.Hint = "servers: " + serverNames(svc)
		return "", "", &d
	}
	for _, s := range svc.Servers {
		if s.IsNATS() {
			return s.Name, s.URL(), nil
		}
	}
	d := diag.New(diag.NoServer, "service %s documents no nats server", svc.Name)
	d.Hint = "start the playground with --nats-url"
	return "", "", &d
}

func serverNames(svc *catalog.Service) string {
	if len(svc.Servers) == 0 {
		return "(none)"
	}
	names := make([]string, len(svc.Servers))
	for i, s := range svc.Servers {
		names[i] = s.Name
	}
	return strings.Join(names, ", ")
}

func brokerDiagnostic(err error) diag.Diagnostic {
	var de *diag.Error
	if errors.As(err, &de) {
		return de.Diagnostic
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return diag.New(diag.NATSTimeout, "timed out waiting for the server")
	}
	return diag.New(diag.NATSPublishRejected, "send failed: %v", err)
}

// rawOrString returns b as raw JSON when it parses, else as a JSON string.
func rawOrString(b []byte) json.RawMessage {
	if json.Valid(b) {
		return json.RawMessage(b)
	}
	s, _ := json.Marshal(string(b))
	return s
}

// RedactURL removes user info from each URL in a comma-separated list.
func RedactURL(raw string) string {
	parts := strings.Split(raw, ",")
	for i, part := range parts {
		part = strings.TrimSpace(part)
		if u, err := url.Parse(part); err == nil && u.User != nil {
			u.User = nil
			part = u.String()
		} else if err != nil && strings.Contains(part, "@") {
			part = part[strings.LastIndex(part, "@")+1:]
		}
		parts[i] = part
	}
	return strings.Join(parts, ",")
}
