// Package nats sends messages over NATS: Core publish, request/reply, and
// JetStream publish. It is the only package that uses the NATS client.
package nats

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/lewlazarus/asyncapi-playground/internal/diag"
	"github.com/lewlazarus/asyncapi-playground/internal/send"
)

// Options holds connection settings. Secret values are only passed to the
// client and never formatted into errors.
type Options struct {
	Creds    string
	NKey     string
	User     string
	Password string
	Token    string
	TLSCA    string
	TLSCert  string
	TLSKey   string
	// ConnectTimeout bounds the first connection; zero uses the client default.
	ConnectTimeout time.Duration
}

// Sender implements send.Sender. It connects to a URL on first use and keeps
// one connection per URL. It is safe for concurrent use.
type Sender struct {
	opts  Options
	mu    sync.Mutex
	conns map[string]*conn
}

type conn struct {
	nc *nats.Conn
	js jetstream.JetStream
	// pubMu serializes Core publishes so a server error after a flush can be
	// attributed to the publish that caused it.
	pubMu sync.Mutex
}

var _ send.Sender = (*Sender)(nil)

// New returns a Sender that has not connected yet.
func New(opts Options) *Sender {
	return &Sender{opts: opts, conns: map[string]*conn{}}
}

// Close closes every connection.
func (s *Sender) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for url, c := range s.conns {
		c.nc.Close()
		delete(s.conns, url)
	}
}

func (s *Sender) options() ([]nats.Option, error) {
	opts := []nats.Option{
		nats.Name("asyncapi-playground"),
		nats.MaxReconnects(-1),
		// Async errors are read back from the connection after each publish.
		nats.ErrorHandler(func(*nats.Conn, *nats.Subscription, error) {}),
	}
	if s.opts.ConnectTimeout > 0 {
		opts = append(opts, nats.Timeout(s.opts.ConnectTimeout))
	}
	if s.opts.Creds != "" {
		opts = append(opts, nats.UserCredentials(s.opts.Creds))
	}
	if s.opts.NKey != "" {
		o, err := nats.NkeyOptionFromSeed(s.opts.NKey)
		if err != nil {
			return nil, errors.New("cannot read the nkey seed file")
		}
		opts = append(opts, o)
	}
	if s.opts.User != "" || s.opts.Password != "" {
		opts = append(opts, nats.UserInfo(s.opts.User, s.opts.Password))
	}
	if s.opts.Token != "" {
		opts = append(opts, nats.Token(s.opts.Token))
	}
	if s.opts.TLSCA != "" {
		opts = append(opts, nats.RootCAs(s.opts.TLSCA))
	}
	if s.opts.TLSCert != "" || s.opts.TLSKey != "" {
		opts = append(opts, nats.ClientCert(s.opts.TLSCert, s.opts.TLSKey))
	}
	return opts, nil
}

func (s *Sender) conn(url string) (*conn, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c := s.conns[url]; c != nil {
		if !c.nc.IsClosed() {
			return c, nil
		}
		delete(s.conns, url)
	}
	opts, err := s.options()
	if err != nil {
		return nil, connectError(url, err)
	}
	nc, err := nats.Connect(url, opts...)
	if err != nil {
		return nil, connectError(url, err)
	}
	js, err := jetstream.New(nc)
	if err != nil {
		nc.Close()
		return nil, connectError(url, err)
	}
	c := &conn{nc: nc, js: js}
	s.conns[url] = c
	return c, nil
}

func connectError(url string, err error) error {
	msg := err.Error()
	for _, secret := range userInfoParts(url) {
		msg = strings.ReplaceAll(msg, secret, "***")
	}
	d := diag.New(diag.NATSConnect, "cannot connect to NATS at %s: %s", send.RedactURL(url), msg)
	d.Hint = "check that the server is running, or pass --nats-url"
	return diag.AsError(d)
}

func userInfoParts(url string) []string {
	var out []string
	for _, part := range strings.Split(url, ",") {
		if i := strings.Index(part, "://"); i >= 0 {
			part = part[i+3:]
		}
		if at := strings.LastIndex(part, "@"); at > 0 {
			out = append(out, part[:at])
		}
	}
	return out
}

func message(r send.Request) *nats.Msg {
	m := nats.NewMsg(r.Subject)
	m.Data = r.Payload
	if len(r.Headers) > 0 {
		m.Header = nats.Header{}
		for k, vs := range r.Headers {
			// Assigned directly so header names keep their exact case.
			m.Header[k] = append([]string(nil), vs...)
		}
	}
	return m
}

// Publish does a Core publish followed by a flush, or a JetStream publish
// when r.Stream is set.
func (s *Sender) Publish(ctx context.Context, r send.Request) (send.Ack, error) {
	c, err := s.conn(r.URL)
	if err != nil {
		return send.Ack{}, err
	}
	m := message(r)
	if r.Stream != "" {
		var opts []jetstream.PublishOpt
		if r.MsgID != "" {
			opts = append(opts, jetstream.WithMsgID(r.MsgID))
		}
		ack, err := c.js.PublishMsg(ctx, m, opts...)
		if err != nil {
			return send.Ack{}, publishError(r, err)
		}
		return send.Ack{Stream: ack.Stream, Sequence: ack.Sequence, Duplicate: ack.Duplicate}, nil
	}

	c.pubMu.Lock()
	defer c.pubMu.Unlock()
	before := c.nc.LastError()
	if err := c.nc.PublishMsg(m); err != nil {
		return send.Ack{}, publishError(r, err)
	}
	if err := c.nc.FlushWithContext(ctx); err != nil {
		return send.Ack{}, publishError(r, err)
	}
	if after := c.nc.LastError(); after != nil && after != before && errors.Is(after, nats.ErrPermissionViolation) &&
		strings.Contains(after.Error(), `"`+r.Subject+`"`) {
		return send.Ack{}, publishError(r, after)
	}
	return send.Ack{}, nil
}

// Request sends a request and waits for the first reply on a private inbox.
func (s *Sender) Request(ctx context.Context, r send.Request) (send.Reply, error) {
	c, err := s.conn(r.URL)
	if err != nil {
		return send.Reply{}, err
	}
	reply, err := c.nc.RequestMsgWithContext(ctx, message(r))
	if err != nil {
		return send.Reply{}, publishError(r, err)
	}
	out := send.Reply{Body: reply.Data, Headers: map[string][]string{}}
	for k, vs := range reply.Header {
		out.Headers[k] = vs
	}
	return out, nil
}

func publishError(r send.Request, err error) error {
	var d diag.Diagnostic
	switch {
	case errors.Is(err, nats.ErrNoResponders) && r.Stream != "":
		d = diag.New(diag.NATSNoStream, "no JetStream stream is bound to subject %s", r.Subject)
		d.Hint = "the document names stream " + r.Stream + "; create it or send with Core NATS instead"
	case errors.Is(err, jetstream.ErrNoStreamResponse):
		d = diag.New(diag.NATSNoStream, "no JetStream stream is bound to subject %s", r.Subject)
		d.Hint = "the document names stream " + r.Stream + "; create it or send with Core NATS instead"
	case errors.Is(err, nats.ErrNoResponders):
		d = diag.New(diag.NATSNoResponders, "no responders for subject %s", r.Subject)
		d.Hint = "start a service that subscribes to this subject"
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, nats.ErrTimeout):
		d = diag.New(diag.NATSTimeout, "timed out after %s waiting on subject %s", r.Timeout, r.Subject)
	case errors.Is(err, nats.ErrConnectionClosed), errors.Is(err, nats.ErrConnectionDraining):
		d = diag.New(diag.NATSConnect, "the NATS connection is closed")
	default:
		d = diag.New(diag.NATSPublishRejected, "the server rejected the message: %v", err)
	}
	return diag.AsError(d)
}
