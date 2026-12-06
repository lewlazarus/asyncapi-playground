package send

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/lewlazarus/asyncapi-playground/internal/catalog"
	"github.com/lewlazarus/asyncapi-playground/internal/diag"
	"github.com/lewlazarus/asyncapi-playground/internal/payload"
	"github.com/lewlazarus/asyncapi-playground/internal/project"
)

type fakeSender struct {
	got      []Request
	ack      Ack
	reply    Reply
	err      error
	requests int
}

func (f *fakeSender) Publish(_ context.Context, r Request) (Ack, error) {
	f.got = append(f.got, r)
	if r.Stream == "" {
		return Ack{}, f.err
	}
	return f.ack, f.err
}

func (f *fakeSender) Request(_ context.Context, r Request) (Reply, error) {
	f.got = append(f.got, r)
	f.requests++
	return f.reply, f.err
}

func pipeline(t *testing.T, fixture string, s Sender) *Pipeline {
	t.Helper()
	cfg, _ := filepath.Abs(filepath.Join("..", "..", "testdata", "projects", fixture, "asyncapi-gen.yaml"))
	c, ds := catalog.LoadProject(project.Options{ConfigPath: cfg})
	if c == nil {
		t.Fatal(ds)
	}
	return &Pipeline{Catalog: c, Validator: payload.NewValidator(), Sender: s}
}

func ptr[T any](v T) *T { return &v }

func codes(ds []diag.Diagnostic) []string {
	var out []string
	for _, d := range ds {
		out = append(out, d.Code)
	}
	return out
}

func wantFail(t *testing.T, st Status, ds []diag.Diagnostic, wantStatus Status, wantCodes ...string) {
	t.Helper()
	if st != wantStatus {
		t.Fatalf("status = %v, want %v (%v)", st, wantStatus, ds)
	}
	if got := codes(ds); !slices.Equal(got, wantCodes) {
		t.Fatalf("codes = %v, want %v (%+v)", got, wantCodes, ds)
	}
}

const validOrder = `{"order_id":"o1","total":{"amount":5,"currency":"EUR"},"items":[]}`

func TestSend_MSG43_CorePublish(t *testing.T) {
	fs := &fakeSender{}
	p := pipeline(t, "basic-pubsub", fs)
	res, st, ds := p.Send(context.Background(), Input{Target: "billing.onUserCreated"})
	wantFail(t, st, ds, StatusOK)
	if res.Mode != "publish" || res.Server != "local" || res.Subject != "users.created" || res.Message != "UserCreated" || !res.Validated {
		t.Errorf("result = %+v", res)
	}
	if !strings.Contains(res.Note, "not confirmed") {
		t.Errorf("MSG-43 note = %q", res.Note)
	}
	r := fs.got[0]
	if r.URL != "nats://localhost:4222" || r.Stream != "" || r.Timeout != DefaultTimeout {
		t.Errorf("request = %+v", r)
	}
	if string(r.Payload) != `{"user_id":"u_123","email":"ann@example.com","plan":"free","created_at":"2026-01-02T15:04:05Z"}` {
		t.Errorf("MSG-10/MSG-14 example payload = %s", r.Payload)
	}
}

func TestSend_MSG14_ExplicitPayloadSentAsGiven(t *testing.T) {
	fs := &fakeSender{}
	p := pipeline(t, "address-refs", fs)
	p.Connection.URL = "nats://127.0.0.1:4222"
	text := "{ \"status\" : \"paid\",\n \"order_id\": \"o_42\" }"
	res, st, ds := p.Send(context.Background(), Input{Target: "orders.publishStatus", Params: map[string]string{"orderId": "o_42"}, Payload: &text})
	wantFail(t, st, ds, StatusOK)
	if string(fs.got[0].Payload) != text || res.Subject != "orders.o_42.status" {
		t.Errorf("sent %q to %s", fs.got[0].Payload, res.Subject)
	}
}

func TestSend_MSG10_SkeletonWhenNoExamples(t *testing.T) {
	p := pipeline(t, "address-refs", &fakeSender{})
	v, st, _ := p.Validate(Input{Target: "orders.publishOrderCreated"})
	if st != StatusOK || *v.Payload != `{"order_id":""}` || !v.Valid {
		t.Errorf("validation = %+v", v)
	}
}

func TestSend_MSG10_ExampleIndex(t *testing.T) {
	p := pipeline(t, "features", &fakeSender{})
	v, _, _ := p.Validate(Input{Target: "orders.publishOrderPlaced", Example: ptr(1), Headers: map[string][]string{"X-Trace": {"t"}}})
	if !strings.Contains(*v.Payload, `"express":true`) || !v.Valid {
		t.Errorf("validation = %+v", v)
	}
	_, st, ds := p.Validate(Input{Target: "orders.publishOrderPlaced", Example: ptr(5)})
	if st != StatusInvalid || ds[0].Code != "" {
		t.Errorf("bad example index: %v %v", st, ds)
	}
}

func TestSend_MSG11_PG3015_MessageNotChosen(t *testing.T) {
	p := pipeline(t, "features", &fakeSender{})
	_, st, ds := p.Validate(Input{Target: "orders.publishMixed"})
	wantFail(t, st, ds, StatusInvalid, diag.MessageNotChosen)
	if !strings.Contains(ds[0].Hint, "OrderPlaced, OrderCancelled") {
		t.Errorf("hint = %q", ds[0].Hint)
	}
	_, st, ds = p.Validate(Input{Target: "orders.publishMixed", Message: ptr("Nope")})
	wantFail(t, st, ds, StatusInvalid, diag.MessageNotChosen)
	v, st, _ := p.Validate(Input{Target: "orders.publishMixed", Message: ptr("OrderCancelled")})
	if st != StatusOK || v.Message != "OrderCancelled" || *v.Payload != `{"order_id":"","reason":""}` {
		t.Errorf("validation = %+v", v)
	}
}

func TestSend_PG3010_PayloadNotJSON(t *testing.T) {
	fs := &fakeSender{}
	p := pipeline(t, "basic-pubsub", fs)
	_, st, ds := p.Send(context.Background(), Input{Target: "billing.onUserCreated", Payload: ptr("{nope")})
	wantFail(t, st, ds, StatusInvalid, diag.PayloadNotJSON)
	if len(fs.got) != 0 {
		t.Error("D8 invalid payloads must not be sent")
	}
}

func TestSend_PG3011_PayloadInvalid(t *testing.T) {
	p := pipeline(t, "basic-pubsub", &fakeSender{})
	v, st, _ := p.Validate(Input{Target: "billing.onUserCreated", Payload: ptr(`{"user_id":"u","plan":"gold"}`)})
	if st != StatusOK || v.Valid || len(v.Diagnostics) != 1 || v.Diagnostics[0].Code != diag.PayloadInvalid {
		t.Fatalf("validation = %+v", v)
	}
	d := v.Diagnostics[0]
	if d.Target != "billing.onUserCreated" || len(d.Errors) != 2 || d.Errors[1].Message != "value must be one of 'free', 'pro'" {
		t.Errorf("diagnostic = %+v", d)
	}
}

func TestSend_MSG15_ForceSendsInvalidPayload(t *testing.T) {
	fs := &fakeSender{}
	p := pipeline(t, "basic-pubsub", fs)
	res, st, ds := p.Send(context.Background(), Input{Target: "billing.onUserCreated", Payload: ptr("not json"), Force: true})
	wantFail(t, st, ds, StatusOK)
	if res.Validated || !res.Forced || string(fs.got[0].Payload) != "not json" {
		t.Errorf("result = %+v", res)
	}
	if len(res.Diagnostics) != 1 || res.Diagnostics[0].Code != diag.PayloadNotJSON || res.Diagnostics[0].Severity != diag.SeverityWarning {
		t.Errorf("diagnostics = %+v", res.Diagnostics)
	}
	var s string
	if json.Unmarshal(res.Payload, &s) != nil || s != "not json" {
		t.Errorf("non-JSON payload must be returned as a string: %s", res.Payload)
	}
}

func TestSend_MSG21_PG3013_HeadersInvalid(t *testing.T) {
	fs := &fakeSender{ack: Ack{Stream: "ORDERS", Sequence: 1}}
	p := pipeline(t, "features", fs)
	in := Input{Target: "orders.publishOrderPlaced", Payload: ptr(validOrder)}
	_, st, ds := p.Send(context.Background(), in)
	wantFail(t, st, ds, StatusInvalid, diag.HeadersInvalid)
	in.Force = true
	res, st, _ := p.Send(context.Background(), in)
	if st != StatusOK || res.Diagnostics[0].Severity != diag.SeverityWarning {
		t.Errorf("MSG-21 force applies to headers: %+v", res)
	}
}

func TestSend_DG01_PayloadAndHeadersReportedTogether(t *testing.T) {
	p := pipeline(t, "features", &fakeSender{})
	_, st, ds := p.Send(context.Background(), Input{Target: "orders.publishOrderPlaced", Payload: ptr(`{}`)})
	wantFail(t, st, ds, StatusInvalid, diag.PayloadInvalid, diag.HeadersInvalid)
}

func TestSend_DG01_SubjectPhaseStopsSend(t *testing.T) {
	p := pipeline(t, "address-refs", &fakeSender{})
	_, st, ds := p.Send(context.Background(), Input{Target: "orders.publishStatus", Payload: ptr("{")})
	wantFail(t, st, ds, StatusInvalid, diag.MissingParam)
	v, _, _ := p.Validate(Input{Target: "orders.publishStatus", Payload: ptr("{")})
	if got := codes(v.Diagnostics); !slices.Equal(got, []string{diag.MissingParam, diag.PayloadNotJSON}) {
		t.Errorf("validate reports every phase: %v", got)
	}
}

func TestSend_SubjectCodes(t *testing.T) {
	p := pipeline(t, "features", &fakeSender{})
	tests := []struct {
		in   Input
		code string
	}{
		{Input{Target: "orders.askQuote"}, diag.MissingParam},
		{Input{Target: "orders.askQuote", Params: map[string]string{"region": "e.u"}}, diag.BadParamValue},
		{Input{Target: "orders.askQuote", Params: map[string]string{"region": "eu", "x": "1"}}, diag.UnknownParam},
		{Input{Target: "orders.onShipmentUpdated", Subject: ptr("shipments.eu.created")}, diag.SubjectMismatch},
		{Input{Target: "orders.ping", Subject: ptr("ping")}, diag.SubjectNotAllowed},
	}
	for _, tt := range tests {
		_, st, ds := p.Send(context.Background(), tt.in)
		wantFail(t, st, ds, StatusInvalid, tt.code)
	}
	v, st, _ := p.Validate(Input{Target: "orders.onShipmentUpdated", Subject: ptr("shipments.eu.updated")})
	if st != StatusOK || v.Subject != "shipments.eu.updated" || !v.Valid {
		t.Errorf("MSG-03 wildcard subject: %+v", v)
	}
}

func TestSend_TargetLookupStatus(t *testing.T) {
	p := pipeline(t, "basic-pubsub", &fakeSender{})
	_, st, ds := p.Send(context.Background(), Input{Target: "billing.nope"})
	wantFail(t, st, ds, StatusNotFound, diag.UnknownRef)
}

func TestSend_IN34_DisabledTarget(t *testing.T) {
	p := pipeline(t, "features", &fakeSender{})
	_, st, ds := p.Send(context.Background(), Input{Target: "orders.exportOrders"})
	wantFail(t, st, ds, StatusInvalid, diag.NonJSONContentType)
	if ds[0].Severity != diag.SeverityError {
		t.Errorf("severity = %s", ds[0].Severity)
	}
}

func TestSend_MSG44_MSG45_RequestReplyChecked(t *testing.T) {
	fs := &fakeSender{reply: Reply{Body: []byte(`{"user_id":"u_123","email":"ann@example.com","error":null}`)}}
	p := pipeline(t, "request-reply", fs)
	p.Connection.URL = "nats://user:secret@127.0.0.1:4222"
	res, st, ds := p.Send(context.Background(), Input{Target: "users.handleGetUser", Payload: ptr(`{"user_id":"u_123"}`), TimeoutMs: ptr(1500)})
	wantFail(t, st, ds, StatusOK)
	if res.Mode != "request" || res.Reply == nil || *res.Reply.Valid != true || *res.Reply.Message != "GetUserResponse" {
		t.Fatalf("result = %+v", res)
	}
	if fs.got[0].URL != "nats://user:secret@127.0.0.1:4222" || fs.got[0].Timeout.Milliseconds() != 1500 {
		t.Errorf("request = %+v", fs.got[0])
	}
	if strings.Contains(res.Server, "secret") || res.Server != "nats://127.0.0.1:4222" {
		t.Errorf("WEB-34 server shown as %q", res.Server)
	}
}

func TestSend_MSG45_PG3012_ReplyInvalid(t *testing.T) {
	fs := &fakeSender{reply: Reply{Body: []byte(`{"user_id":1}`)}}
	p := pipeline(t, "request-reply", fs)
	p.Connection.URL = "nats://127.0.0.1:4222"
	res, st, ds := p.Send(context.Background(), Input{Target: "users.handleGetUser", Payload: ptr(`{"user_id":"u"}`)})
	wantFail(t, st, ds, StatusOK)
	if *res.Reply.Valid || res.Reply.Message != nil || len(res.Reply.Errors) == 0 {
		t.Errorf("reply = %+v", res.Reply)
	}
	if got := codes(res.Diagnostics); !slices.Equal(got, []string{diag.ReplyInvalid}) {
		t.Errorf("codes = %v", got)
	}
	if string(res.Reply.Body) != `{"user_id":1}` {
		t.Errorf("reply still shown: %s", res.Reply.Body)
	}
}

func TestSend_MSG45a_PG3014_ReplyUnchecked(t *testing.T) {
	fs := &fakeSender{reply: Reply{Body: []byte("pong")}}
	p := pipeline(t, "features", fs)
	res, st, ds := p.Send(context.Background(), Input{Target: "orders.ping", Mode: ptr("request")})
	wantFail(t, st, ds, StatusOK)
	if res.Reply.Valid != nil || res.Diagnostics[0].Code != diag.ReplyUnchecked || res.Diagnostics[0].Severity != diag.SeverityWarning {
		t.Errorf("result = %+v", res)
	}
}

func TestSend_MSG46_PublishOnReplyOperation(t *testing.T) {
	fs := &fakeSender{}
	p := pipeline(t, "request-reply", fs)
	p.Connection.URL = "nats://127.0.0.1:4222"
	res, st, ds := p.Send(context.Background(), Input{Target: "users.handleGetUser", Mode: ptr("publish"), Payload: ptr(`{"user_id":"u"}`)})
	wantFail(t, st, ds, StatusOK)
	if fs.requests != 0 || res.Reply != nil || !strings.Contains(res.Note, "No reply subject") {
		t.Errorf("result = %+v", res)
	}
}

func TestSend_MSG45b_PG3016_RequestOnStream(t *testing.T) {
	p := pipeline(t, "features", &fakeSender{})
	_, st, ds := p.Send(context.Background(), Input{Target: "orders.publishOrderPlaced", Mode: ptr("request")})
	wantFail(t, st, ds, StatusInvalid, diag.RequestOnStream)
}

func TestSend_MSG47_JetStreamPublish(t *testing.T) {
	fs := &fakeSender{ack: Ack{Stream: "ORDERS", Sequence: 42}}
	p := pipeline(t, "features", fs)
	in := Input{Target: "orders.publishOrderPlaced", Headers: map[string][]string{"X-Trace": {"t"}}, MsgID: ptr("m-1")}
	res, st, ds := p.Send(context.Background(), in)
	wantFail(t, st, ds, StatusOK)
	if res.Mode != "jetstream" || res.Ack == nil || res.Ack.Sequence != 42 || len(res.Diagnostics) != 0 {
		t.Errorf("result = %+v", res)
	}
	if r := fs.got[0]; r.Stream != "ORDERS" || r.MsgID != "m-1" || r.Headers["X-Trace"][0] != "t" {
		t.Errorf("MSG-22 request = %+v", r)
	}
}

func TestSend_PG4005_StreamMismatch(t *testing.T) {
	fs := &fakeSender{ack: Ack{Stream: "OTHER", Sequence: 1}}
	p := pipeline(t, "features", fs)
	res, st, _ := p.Send(context.Background(), Input{Target: "orders.publishOrderPlaced", Headers: map[string][]string{"X-Trace": {"t"}}})
	if st != StatusOK || codes(res.Diagnostics)[0] != diag.NATSStreamMismatch || res.Diagnostics[0].Severity != diag.SeverityWarning {
		t.Errorf("result = %+v", res)
	}
}

func TestSend_MSG48_CoreInsteadOfJetStream(t *testing.T) {
	fs := &fakeSender{}
	p := pipeline(t, "features", fs)
	res, st, ds := p.Send(context.Background(), Input{Target: "orders.publishOrderPlaced", Core: true, MsgID: ptr("m"), Headers: map[string][]string{"X-Trace": {"t"}}})
	wantFail(t, st, ds, StatusOK)
	if res.Mode != "publish" || res.Ack != nil || fs.got[0].Stream != "" || fs.got[0].MsgID != "" {
		t.Errorf("result = %+v request = %+v", res, fs.got[0])
	}
}

func TestSend_MSG40_PG3009_ServerSelection(t *testing.T) {
	fs := &fakeSender{}
	p := pipeline(t, "request-reply", fs)
	_, st, ds := p.Send(context.Background(), Input{Target: "users.handleGetUser", Payload: ptr(`{"user_id":"u"}`)})
	wantFail(t, st, ds, StatusInvalid, diag.NoServer)

	p = pipeline(t, "features", fs)
	p.Connection.ServerName = "staging"
	res, st, _ := p.Send(context.Background(), Input{Target: "orders.ping"})
	if st != StatusOK || res.Server != "staging" || fs.got[len(fs.got)-1].URL != "nats://nats.staging.example.com:4222" {
		t.Errorf("named server: %+v", res)
	}
	p.Connection.ServerName = "legacy"
	_, st, ds = p.Send(context.Background(), Input{Target: "orders.ping"})
	wantFail(t, st, ds, StatusInvalid, diag.NoServer)
	p.Connection.ServerName = "nope"
	_, st, ds = p.Send(context.Background(), Input{Target: "orders.ping"})
	wantFail(t, st, ds, StatusInvalid, diag.NoServer)
}

func TestSend_BrokerErrors(t *testing.T) {
	fs := &fakeSender{err: diag.AsError(diag.New(diag.NATSNoResponders, "no responders"))}
	p := pipeline(t, "features", fs)
	_, st, ds := p.Send(context.Background(), Input{Target: "orders.ping", Mode: ptr("request")})
	wantFail(t, st, ds, StatusBroker, diag.NATSNoResponders)
	if ds[0].Target != "orders.ping" {
		t.Errorf("target = %q", ds[0].Target)
	}
}

func TestSend_WEB33_TimeoutCapped(t *testing.T) {
	fs := &fakeSender{}
	p := pipeline(t, "features", fs)
	_, _, _ = p.Send(context.Background(), Input{Target: "orders.ping", TimeoutMs: ptr(10 * 60 * 1000)})
	if fs.got[0].Timeout != MaxTimeout {
		t.Errorf("timeout = %v", fs.got[0].Timeout)
	}
}

func TestSend_InvalidMode(t *testing.T) {
	p := pipeline(t, "features", &fakeSender{})
	_, st, ds := p.Send(context.Background(), Input{Target: "orders.ping", Mode: ptr("subscribe")})
	if st != StatusInvalid || len(ds) != 1 {
		t.Errorf("st = %v ds = %v", st, ds)
	}
}

func TestRedactURL(t *testing.T) {
	for in, want := range map[string]string{
		"nats://u:p@h:4222":                   "nats://h:4222",
		"nats://token@h:4222, nats://h2:4222": "nats://h:4222,nats://h2:4222",
		"nats://h:4222":                       "nats://h:4222",
	} {
		if got := RedactURL(in); got != want {
			t.Errorf("RedactURL(%q) = %q, want %q", in, got, want)
		}
	}
}
