package nats

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/lewlazarus/asyncapi-playground/internal/catalog"
	"github.com/lewlazarus/asyncapi-playground/internal/diag"
	"github.com/lewlazarus/asyncapi-playground/internal/payload"
	"github.com/lewlazarus/asyncapi-playground/internal/project"
	"github.com/lewlazarus/asyncapi-playground/internal/send"
)

// startServer runs an in-process NATS server with JetStream and two users:
// "app" may do anything, "limited" may not publish to forbidden.>.
func startServer(t *testing.T) (url string, admin *nats.Conn) {
	t.Helper()
	opts := &server.Options{
		Host:       "127.0.0.1",
		Port:       -1,
		JetStream:  true,
		StoreDir:   t.TempDir(),
		NoLog:      true,
		NoSigs:     true,
		MaxPayload: 4096,
		Users: []*server.User{
			{Username: "app", Password: "s3cret"},
			{Username: "limited", Password: "pw", Permissions: &server.Permissions{
				Publish: &server.SubjectPermission{Deny: []string{"forbidden.>"}},
			}},
		},
	}
	s, err := server.NewServer(opts)
	if err != nil {
		t.Fatal(err)
	}
	go s.Start()
	if !s.ReadyForConnections(10 * time.Second) {
		t.Fatal("nats-server did not start")
	}
	t.Cleanup(s.Shutdown)
	url = "nats://" + s.Addr().String()
	admin, err = nats.Connect(url, nats.UserInfo("app", "s3cret"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	return url, admin
}

func newSender(t *testing.T, user, password string) *Sender {
	t.Helper()
	s := New(Options{User: user, Password: password, ConnectTimeout: 2 * time.Second})
	t.Cleanup(s.Close)
	return s
}

func code(t *testing.T, err error) string {
	t.Helper()
	var de *diag.Error
	if !errors.As(err, &de) {
		t.Fatalf("err = %v, want *diag.Error", err)
	}
	return de.Diagnostic.Code
}

func ctx(t *testing.T) context.Context {
	c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	return c
}

func TestNATS_MSG43_CorePublishWithExactHeaders(t *testing.T) {
	url, admin := startServer(t)
	sub, err := admin.SubscribeSync("users.created")
	if err != nil {
		t.Fatal(err)
	}
	_ = admin.Flush()
	s := newSender(t, "app", "s3cret")
	ack, err := s.Publish(ctx(t), send.Request{URL: url, Subject: "users.created", Payload: []byte(`{"a":1}`),
		Headers: map[string][]string{"x-lower-Case": {"v1", "v2"}}})
	if err != nil || ack != (send.Ack{}) {
		t.Fatalf("publish: %v %v", ack, err)
	}
	m, err := sub.NextMsg(2 * time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if string(m.Data) != `{"a":1}` || strings.Join(m.Header["x-lower-Case"], ",") != "v1,v2" {
		t.Errorf("MSG-20 got data %s headers %v", m.Data, m.Header)
	}
}

func TestNATS_MSG42_OneConnectionPerURL(t *testing.T) {
	url, _ := startServer(t)
	s := newSender(t, "app", "s3cret")
	for range 3 {
		if _, err := s.Publish(ctx(t), send.Request{URL: url, Subject: "x", Payload: []byte("1")}); err != nil {
			t.Fatal(err)
		}
	}
	if len(s.conns) != 1 {
		t.Errorf("connections = %d", len(s.conns))
	}
}

func TestNATS_MSG44_RequestReply(t *testing.T) {
	url, admin := startServer(t)
	_, err := admin.Subscribe("users.get", func(m *nats.Msg) {
		r := nats.NewMsg(m.Reply)
		r.Data = append([]byte("echo:"), m.Data...)
		r.Header = nats.Header{"X-Reply": {"yes"}}
		_ = m.RespondMsg(r)
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = admin.Flush()
	s := newSender(t, "app", "s3cret")
	reply, err := s.Request(ctx(t), send.Request{URL: url, Subject: "users.get", Payload: []byte("hi")})
	if err != nil {
		t.Fatal(err)
	}
	if string(reply.Body) != "echo:hi" || reply.Headers["X-Reply"][0] != "yes" {
		t.Errorf("reply = %+v", reply)
	}
}

func TestNATS_PG4002_NoResponders(t *testing.T) {
	url, _ := startServer(t)
	_, err := newSender(t, "app", "s3cret").Request(ctx(t), send.Request{URL: url, Subject: "nobody.home", Payload: []byte("{}")})
	if c := code(t, err); c != diag.NATSNoResponders {
		t.Errorf("code = %s", c)
	}
}

func TestNATS_PG4003_Timeout(t *testing.T) {
	url, admin := startServer(t)
	if _, err := admin.Subscribe("slow", func(*nats.Msg) {}); err != nil {
		t.Fatal(err)
	}
	_ = admin.Flush()
	c, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	_, err := newSender(t, "app", "s3cret").Request(c, send.Request{URL: url, Subject: "slow", Payload: []byte("{}"), Timeout: 200 * time.Millisecond})
	if c := code(t, err); c != diag.NATSTimeout {
		t.Errorf("code = %s", c)
	}
}

func TestNATS_MSG47_MSG48_JetStreamPublishAndDedup(t *testing.T) {
	url, admin := startServer(t)
	js, _ := jetstream.New(admin)
	if _, err := js.CreateStream(ctx(t), jetstream.StreamConfig{Name: "ORDERS", Subjects: []string{"orders.>"}}); err != nil {
		t.Fatal(err)
	}
	s := newSender(t, "app", "s3cret")
	req := send.Request{URL: url, Subject: "orders.placed", Payload: []byte(`{}`), Stream: "ORDERS", MsgID: "m-1"}
	ack, err := s.Publish(ctx(t), req)
	if err != nil || ack.Stream != "ORDERS" || ack.Sequence != 1 || ack.Duplicate {
		t.Fatalf("ack = %+v %v", ack, err)
	}
	ack, err = s.Publish(ctx(t), req)
	if err != nil || !ack.Duplicate {
		t.Errorf("MSG-48 Nats-Msg-Id must de-duplicate: %+v %v", ack, err)
	}
}

func TestNATS_PG4004_NoStream(t *testing.T) {
	url, _ := startServer(t)
	_, err := newSender(t, "app", "s3cret").Publish(ctx(t), send.Request{URL: url, Subject: "nostream.here", Payload: []byte(`{}`), Stream: "NOPE"})
	if c := code(t, err); c != diag.NATSNoStream {
		t.Errorf("code = %s (%v)", c, err)
	}
}

func TestNATS_PG4001_ConnectFailsWithoutLeakingSecrets(t *testing.T) {
	url, _ := startServer(t)
	_, err := newSender(t, "app", "wrong-password").Publish(ctx(t), send.Request{URL: url, Subject: "x", Payload: []byte("1")})
	if c := code(t, err); c != diag.NATSConnect {
		t.Errorf("code = %s", c)
	}
	if strings.Contains(err.Error(), "wrong-password") {
		t.Errorf("MSG-41 secret leaked: %v", err)
	}

	withUserInfo := strings.Replace(url, "nats://", "nats://app:topsecret@", 1)
	withUserInfo = withUserInfo[:strings.LastIndex(withUserInfo, ":")] + ":1"
	_, err = New(Options{ConnectTimeout: time.Second}).Publish(ctx(t), send.Request{URL: withUserInfo, Subject: "x", Payload: []byte("1")})
	if c := code(t, err); c != diag.NATSConnect || strings.Contains(err.Error(), "topsecret") {
		t.Errorf("err = %v", err)
	}
}

func TestNATS_PG4006_PublishRejected(t *testing.T) {
	url, _ := startServer(t)
	s := newSender(t, "limited", "pw")
	_, err := s.Publish(ctx(t), send.Request{URL: url, Subject: "forbidden.x", Payload: []byte("1")})
	if c := code(t, err); c != diag.NATSPublishRejected {
		t.Errorf("permissions: code = %s", c)
	}
	if _, err := s.Publish(ctx(t), send.Request{URL: url, Subject: "allowed.x", Payload: []byte("1")}); err != nil {
		t.Errorf("a later allowed publish must succeed: %v", err)
	}
	_, err = s.Publish(ctx(t), send.Request{URL: url, Subject: "allowed.x", Payload: make([]byte, 8192)})
	if c := code(t, err); c != diag.NATSPublishRejected {
		t.Errorf("max payload: code = %s", c)
	}
}

func TestNATS_EndToEnd_RequestReplyGolden(t *testing.T) {
	url, admin := startServer(t)
	_, err := admin.Subscribe("users.get", func(m *nats.Msg) {
		_ = m.Respond([]byte(`{"user_id":"u_123","email":"ann@example.com","error":null}`))
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = admin.Flush()

	cfg, _ := filepath.Abs(filepath.Join("..", "..", "..", "testdata", "projects", "request-reply", "asyncapi-gen.yaml"))
	c, ds := catalog.LoadProject(project.Options{ConfigPath: cfg})
	if c == nil {
		t.Fatal(ds)
	}
	p := &send.Pipeline{
		Catalog:    c,
		Validator:  payload.NewValidator(),
		Sender:     newSender(t, "app", "s3cret"),
		Connection: send.Connection{URL: url},
	}
	text := `{"user_id":"u_123"}`
	res, st, ds := p.Send(ctx(t), send.Input{Target: "handleGetUser", Payload: &text})
	if st != send.StatusOK {
		t.Fatalf("status %v: %v", st, ds)
	}
	if res.Reply == nil || res.Reply.Valid == nil || !*res.Reply.Valid || *res.Reply.Message != "GetUserResponse" {
		t.Errorf("reply = %+v", res.Reply)
	}
}
