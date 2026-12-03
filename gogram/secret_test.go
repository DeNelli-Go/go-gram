package gogram

import (
	"context"
	"encoding/json"
	"math/big"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/shamilhabeebnelli/go-gram/secret"
)

const secretPrimeHex = "C71CAEB9C6B1C9048E6C522F70F13F73980D40238E3E21C14934D037563D930F48198A0AA7C14058229493D22530F4DBFA336F6E0AC925139543AED44CCE7C3720FD51F69458705AC68CD4FE6B6B13ABDC9746512969328454F18FAF8C595F642477FE96BB2A941D5BCD1D4AC8CC49880708FA9B378E3C4F3A9060BEE67CF9A4A4A695811051907E162753B56B0F6B410DBA74D8A84B2A14B3144E0EF1284754FD17ED950D5965B4B9DD46582DB1178D169C6BC465B0D6FF9CA3928FEF5B9AE4E418FC15E83EBEA0F87FA9FF5EED70050DED2849F47BF959D956850CE929851F0D8115F635B105EE2E4E15D04B2454BF6F4FADF034B10403119CD8E3B92FCC5B"

// relay is an in-memory stand-in for the Telegram server's secret chat methods.
type relay struct {
	mu      sync.Mutex
	a, b    *Client
	p       []byte
	g       int
	qts     int
	acked   []int32
	hits    map[string]int
	discard int
}

func newRelay(t *testing.T) *relay {
	t.Helper()
	pb, _ := new(big.Int).SetString(secretPrimeHex, 16)
	r := &relay{p: pb.Bytes(), hits: map[string]int{}}
	for _, g := range []int{2, 3, 4, 5, 6, 7} {
		if secret.CheckParams(r.p, g) == nil {
			r.g = g
			break
		}
	}
	if r.g == 0 {
		t.Fatal("no generator")
	}
	r.a, r.b = NewClient(Config{}), NewClient(Config{})
	r.a.selfID, r.b.selfID = 1, 2
	r.a.sec().invoke = r.handler(r.a)
	r.b.sec().invoke = r.handler(r.b)
	return r
}

func (r *relay) other(c *Client) *Client {
	if c == r.a {
		return r.b
	}
	return r.a
}

func (r *relay) handler(from *Client) func(context.Context, *Object) (any, error) {
	return func(ctx context.Context, req *Object) (any, error) {
		r.mu.Lock()
		r.hits[req.Name]++
		r.mu.Unlock()
		to := r.other(from)
		switch req.Name {
		case "messages.getDhConfig":
			return TL("messages.dhConfig", "g", r.g, "p", r.p, "version", 1, "random", []byte{}), nil
		case "messages.requestEncryption":
			to.dispatch(ctx, TL("updateEncryption", "date", 1, "chat", TL("encryptedChatRequested",
				"id", 7, "access_hash", 100, "admin_id", 1, "participant_id", 2, "g_a", req.Get("g_a"))))
			return TL("encryptedChatWaiting", "id", 7, "access_hash", 99, "admin_id", 1, "participant_id", 2), nil
		case "messages.acceptEncryption":
			to.dispatch(ctx, TL("updateEncryption", "date", 1, "chat", TL("encryptedChat",
				"id", 7, "access_hash", 99, "admin_id", 1, "participant_id", 2,
				"g_a_or_b", req.Get("g_b"), "key_fingerprint", req.Get("key_fingerprint"))))
			return TL("encryptedChat", "id", 7), nil
		case "messages.sendEncrypted":
			r.mu.Lock()
			r.qts++
			q := r.qts
			r.mu.Unlock()
			to.dispatch(ctx, TL("updateNewEncryptedMessage", "qts", q, "message", TL("encryptedMessage",
				"random_id", req.Get("random_id"), "chat_id", 7, "date", 5, "bytes", req.Get("data"))))
			return TL("messages.sentEncryptedMessage", "date", 5), nil
		case "messages.discardEncryption":
			to.dispatch(ctx, TL("updateEncryption", "date", 1, "chat", TL("encryptedChatDiscarded", "id", 7)))
			return true, nil
		case "messages.receivedQueue":
			return []any{}, nil
		}
		return nil, nil
	}
}

func waitState(t *testing.T, c *Client, want string) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if s, err := c.SecretChatState(7); err == nil && s == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	s, err := c.SecretChatState(7)
	t.Fatalf("state never became %q (got %q, %v)", want, s, err)
}

func recvOne(t *testing.T, ch chan *SecretMessage) *SecretMessage {
	t.Helper()
	select {
	case m := <-ch:
		return m
	case <-time.After(3 * time.Second):
		t.Fatal("no secret message arrived")
		return nil
	}
}

func TestSecretChatEndToEnd(t *testing.T) {
	r := newRelay(t)
	ctx := context.Background()
	gotReq := make(chan SecretRequest, 1)
	r.b.OnSecretRequest(func(_ context.Context, q SecretRequest) bool { gotReq <- q; return true })
	atA, atB := make(chan *SecretMessage, 4), make(chan *SecretMessage, 4)
	r.a.OnSecretMessage(func(_ context.Context, m *SecretMessage) { atA <- m })
	r.b.OnSecretMessage(func(_ context.Context, m *SecretMessage) { atB <- m })
	r.a.users[5] = 55

	id, err := r.a.RequestSecretChat(ctx, int64(5))
	if err != nil || id != 7 {
		t.Fatalf("request: %d %v", id, err)
	}
	if q := <-gotReq; q.ChatID != 7 || q.UserID != 1 {
		t.Fatalf("request seen by b: %+v", q)
	}
	waitState(t, r.a, "ready")
	waitState(t, r.b, "ready")

	if _, err := r.a.SendSecret(ctx, 7, "hello bob", SelfDestruct(10)); err != nil {
		t.Fatal(err)
	}
	m := recvOne(t, atB)
	if m.Text != "hello bob" || m.TTL != 10 || m.UserID != 1 {
		t.Fatalf("%+v", m)
	}
	if _, err := r.b.SendSecret(ctx, 7, "hi alice"); err != nil {
		t.Fatal(err)
	}
	if m := recvOne(t, atA); m.Text != "hi alice" {
		t.Fatalf("%+v", m)
	}
	if err := r.b.SendSecretAction(ctx, 7, secret.Action{Kind: "typing", Typing: true}); err != nil {
		t.Fatal(err)
	}
	if m := recvOne(t, atA); m.Service != "typing" {
		t.Fatalf("%+v", m)
	}
	r.mu.Lock()
	acked := r.hits["messages.receivedQueue"]
	r.mu.Unlock()
	_ = acked

	if err := r.a.DiscardSecretChat(ctx, 7); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 200; i++ {
		if _, err := r.b.SecretChatState(7); err != nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := r.b.SecretChatState(7); err == nil {
		t.Fatal("discard did not reach b")
	}
	if _, err := r.a.SendSecret(ctx, 7, "gone"); err == nil {
		t.Fatal("sent into a discarded chat")
	}
}

func TestSecretRequestWaitsWithoutHandler(t *testing.T) {
	r := newRelay(t)
	ctx := context.Background()
	r.a.users[5] = 55
	if _, err := r.a.RequestSecretChat(ctx, int64(5)); err != nil {
		t.Fatal(err)
	}
	waitState(t, r.b, "requested")
	if s, _ := r.a.SecretChatState(7); s != "waiting" {
		t.Fatalf("a is %s", s)
	}
	if err := r.b.AcceptSecretChat(ctx, 7); err != nil {
		t.Fatal(err)
	}
	waitState(t, r.a, "ready")
}

func TestSecretSessionPersistence(t *testing.T) {
	r := newRelay(t)
	ctx := context.Background()
	file := filepath.Join(t.TempDir(), "s.json")
	r.a.cfg.SessionFile = file
	r.b.OnSecretRequest(func(context.Context, SecretRequest) bool { return true })
	r.a.users[5] = 55
	if _, err := r.a.RequestSecretChat(ctx, int64(5)); err != nil {
		t.Fatal(err)
	}
	waitState(t, r.a, "ready")
	waitState(t, r.b, "ready")
	var d sessionData
	for i := 0; i < 200; i++ { // the save runs right after the state flips
		if raw, err := os.ReadFile(file); err == nil && json.Unmarshal(raw, &d) == nil &&
			len(d.Secret) == 1 && d.Secret[0].State == secret.StateReady {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(d.Secret) != 1 || d.Secret[0].State != secret.StateReady {
		t.Fatalf("session has %+v", d.Secret)
	}
	a2 := NewClient(Config{})
	a2.loadSecrets(d.Secret)
	a2.sec().invoke = r.handler(a2)
	r.a = a2
	atB := make(chan *SecretMessage, 1)
	r.b.OnSecretMessage(func(_ context.Context, m *SecretMessage) { atB <- m })
	if _, err := a2.SendSecret(ctx, 7, "after restart"); err != nil {
		t.Fatal(err)
	}
	if m := recvOne(t, atB); m.Text != "after restart" {
		t.Fatalf("%+v", m)
	}
}

func TestSecretGapAsksForResend(t *testing.T) {
	r := newRelay(t)
	ctx := context.Background()
	r.b.OnSecretRequest(func(context.Context, SecretRequest) bool { return true })
	r.a.users[5] = 55
	r.a.RequestSecretChat(ctx, int64(5))
	waitState(t, r.a, "ready")
	waitState(t, r.b, "ready")
	atB := make(chan *SecretMessage, 4)
	r.b.OnSecretMessage(func(_ context.Context, m *SecretMessage) { atB <- m })
	// Swallow the first message on its way to b so the second one shows a gap.
	r.a.sec().invoke = func(ctx context.Context, req *Object) (any, error) {
		if req.Name == "messages.sendEncrypted" {
			r.a.sec().invoke = r.handler(r.a)
			return nil, nil
		}
		return r.handler(r.a)(ctx, req)
	}
	r.a.SendSecret(ctx, 7, "lost", SecretSilent())
	r.a.SendSecret(ctx, 7, "second")
	for i := 0; i < 200; i++ {
		r.mu.Lock()
		n := r.hits["messages.sendEncrypted"]
		r.mu.Unlock()
		if n >= 2 { // b answered the gap with a resend request
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	r.mu.Lock()
	n := r.hits["messages.sendEncrypted"]
	r.mu.Unlock()
	if n < 2 {
		t.Fatal("b did not ask for a resend")
	}
	select {
	case m := <-atB:
		t.Fatalf("message after a gap was delivered: %+v", m)
	default:
	}
}

func TestSecretUpdatesFlatten(t *testing.T) {
	enc := TL("updateEncryption", "chat", TL("encryptedChatEmpty", "id", 1))
	msg := TL("updateNewEncryptedMessage", "qts", 1)
	other := TL("updateNewMessage")
	w := TL("updates", "updates", []any{other, enc, msg})
	if got := secretUpdates(w); len(got) != 2 {
		t.Fatalf("got %d", len(got))
	}
	if got := secretUpdates(TL("updateShort", "update", enc)); len(got) != 1 {
		t.Fatal("updateShort")
	}
	if secretUpdates(other) != nil {
		t.Fatal("plain update matched")
	}
}

func TestDifferenceCarriesEncryptedMessages(t *testing.T) {
	c := NewClient(Config{})
	c.diffFn = func(ctx context.Context, pts, qts, date int32) (*Object, error) {
		st := TL("updates.state", "pts", 1, "qts", 2, "seq", 1, "date", 3)
		return TL("updates.difference", "new_messages", []any{}, "other_updates", []any{},
			"new_encrypted_messages", []any{TL("encryptedMessage", "chat_id", 7)},
			"users", []any{}, "chats", []any{}, "state", st), nil
	}
	out, err := c.collectDifference(context.Background())
	if err != nil || len(out) != 1 || out[0].Name != "updateNewEncryptedMessage" {
		t.Fatalf("%v %v", out, err)
	}
}
