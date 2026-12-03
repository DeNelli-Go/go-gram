package gogram

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/shamilhabeebnelli/go-gram/secret"
)

// SecretMessage is something received in an end-to-end encrypted secret chat.
type SecretMessage struct {
	ChatID    int32
	UserID    int64 // the other participant
	RandomID  int64
	Text      string
	TTL       int  // self-destruct seconds, 0 if none
	HasMedia  bool // media is present; go-gram does not decode secret media
	Service   string
	Date      time.Time
	Silent    bool
	ReplyToID int64 // random id of the replied-to message
	Action    *secret.Action
}

// SecretRequest describes an incoming secret chat request.
type SecretRequest struct {
	ChatID int32
	UserID int64
}

type secretState struct {
	chats    map[int32]*secret.Chat
	dhP      []byte
	dhG      int
	dhVer    int
	onMsg    []func(context.Context, *SecretMessage)
	onReq    func(context.Context, SecretRequest) bool
	invoke   func(ctx context.Context, req *Object) (any, error) // test hook
	pendings map[int64]*secret.Chat                              // initiated chats keyed by user id until the server answers
}

func (c *Client) sec() *secretState {
	if c.secrets == nil {
		c.secrets = &secretState{chats: map[int32]*secret.Chat{}, pendings: map[int64]*secret.Chat{}}
	}
	return c.secrets
}

func (c *Client) secInvoke(ctx context.Context, req *Object) (any, error) {
	c.secmu.Lock()
	h := c.sec().invoke
	c.secmu.Unlock()
	if h != nil {
		return h(ctx, req)
	}
	return c.Invoke(ctx, req)
}

// OnSecretMessage registers a handler for messages arriving in secret chats.
func (c *Client) OnSecretMessage(h func(context.Context, *SecretMessage)) {
	c.secmu.Lock()
	defer c.secmu.Unlock()
	s := c.sec()
	s.onMsg = append(s.onMsg, h)
}

// OnSecretRequest registers the decision for incoming secret chat requests.
// Return true to accept. Without a handler requests wait for AcceptSecretChat.
func (c *Client) OnSecretRequest(h func(context.Context, SecretRequest) bool) {
	c.secmu.Lock()
	defer c.secmu.Unlock()
	c.sec().onReq = h
}

// loadSecrets restores chats from the session data.
func (c *Client) loadSecrets(snaps []secret.Snapshot) {
	c.secmu.Lock()
	defer c.secmu.Unlock()
	s := c.sec()
	for _, sn := range snaps {
		if ch, err := secret.Restore(sn); err == nil && ch.State() != secret.StateDiscarded {
			s.chats[sn.ID] = ch
		}
	}
}

// secretSnapshots lists the chats worth keeping across restarts.
func (c *Client) secretSnapshots() []secret.Snapshot {
	c.secmu.Lock()
	defer c.secmu.Unlock()
	var out []secret.Snapshot
	for _, ch := range c.sec().chats {
		if ch.State() != secret.StateDiscarded {
			out = append(out, ch.Snapshot())
		}
	}
	return out
}

func (c *Client) persistSecrets() {
	c.mu.Lock()
	c.data.Secret = c.secretSnapshots()
	c.mu.Unlock()
	c.saveSession()
}

// dhConfig returns the group parameters, asking the server when not cached.
func (c *Client) dhConfig(ctx context.Context) ([]byte, int, error) {
	c.secmu.Lock()
	s := c.sec()
	ver := s.dhVer
	if s.dhP != nil {
		p, g := s.dhP, s.dhG
		c.secmu.Unlock()
		return p, g, nil
	}
	c.secmu.Unlock()
	v, err := c.secInvoke(ctx, TL("messages.getDhConfig", "version", ver, "random_length", 0))
	if err != nil {
		return nil, 0, err
	}
	o, ok := v.(*Object)
	if !ok || o.Name != "messages.dhConfig" {
		return nil, 0, errors.New("gogram: unexpected getDhConfig answer")
	}
	p, g := bytesOf(o.Get("p")), int(o.Int("g"))
	if err := secret.CheckParams(p, g); err != nil {
		return nil, 0, err
	}
	c.secmu.Lock()
	s.dhP, s.dhG, s.dhVer = p, g, int(o.Int("version"))
	c.secmu.Unlock()
	return p, g, nil
}

func (c *Client) secretChat(id int32) (*secret.Chat, error) {
	c.secmu.Lock()
	defer c.secmu.Unlock()
	ch := c.sec().chats[id]
	if ch == nil {
		return nil, fmt.Errorf("gogram: unknown secret chat %d", id)
	}
	return ch, nil
}

func inputEncrypted(ch *secret.Chat) *Object {
	return TL("inputEncryptedChat", "chat_id", ch.ID, "access_hash", ch.AccessHash)
}

// RequestSecretChat asks a user to open a secret chat and returns its id. The
// chat becomes usable once the other side accepts; watch for it with
// SecretChatReady or just try SendSecret.
func (c *Client) RequestSecretChat(ctx context.Context, peer any) (int32, error) {
	iu, err := c.inputUser(ctx, peer)
	if err != nil {
		return 0, err
	}
	p, g, err := c.dhConfig(ctx)
	if err != nil {
		return 0, err
	}
	ch, ga, err := secret.NewRequest(p, g, iu.Int("user_id"))
	if err != nil {
		return 0, err
	}
	rid := int32(binary.LittleEndian.Uint32(randBytes(4)))
	v, err := c.secInvoke(ctx, TL("messages.requestEncryption", "user_id", iu, "random_id", rid, "g_a", ga))
	if err != nil {
		return 0, err
	}
	o, ok := v.(*Object)
	if !ok || (o.Name != "encryptedChatWaiting" && o.Name != "encryptedChat") {
		return 0, errors.New("gogram: unexpected requestEncryption answer")
	}
	ch.ID, ch.AccessHash = int32(o.Int("id")), o.Int("access_hash")
	c.secmu.Lock()
	c.sec().chats[ch.ID] = ch
	c.secmu.Unlock()
	c.persistSecrets()
	return ch.ID, nil
}

// AcceptSecretChat answers a pending request.
func (c *Client) AcceptSecretChat(ctx context.Context, id int32) error {
	ch, err := c.secretChat(id)
	if err != nil {
		return err
	}
	p, g, err := c.dhConfig(ctx)
	if err != nil {
		return err
	}
	gb, fp, err := ch.Accept(p, g)
	if err != nil {
		return err
	}
	_, err = c.secInvoke(ctx, TL("messages.acceptEncryption", "peer", inputEncrypted(ch), "g_b", gb, "key_fingerprint", fp))
	if err != nil {
		return err
	}
	c.persistSecrets()
	return nil
}

// DiscardSecretChat closes a secret chat on both sides.
func (c *Client) DiscardSecretChat(ctx context.Context, id int32) error {
	ch, err := c.secretChat(id)
	if err != nil {
		return err
	}
	ch.Discard()
	c.secmu.Lock()
	delete(c.sec().chats, id)
	c.secmu.Unlock()
	c.persistSecrets()
	_, err = c.secInvoke(ctx, TL("messages.discardEncryption", "chat_id", id))
	return err
}

// SecretChatState reports where a secret chat stands: "waiting", "requested",
// "ready" or "discarded".
func (c *Client) SecretChatState(id int32) (string, error) {
	ch, err := c.secretChat(id)
	if err != nil {
		return "", err
	}
	return string(ch.State()), nil
}

// SecretOption tunes an outgoing secret message.
type SecretOption func(*secretOpts)

type secretOpts struct {
	ttl    int
	reply  int64
	silent bool
}

// SelfDestruct makes the message vanish after the given seconds once read.
func SelfDestruct(seconds int) SecretOption { return func(o *secretOpts) { o.ttl = seconds } }

// SecretReplyTo replies to a secret message by its random id.
func SecretReplyTo(randomID int64) SecretOption { return func(o *secretOpts) { o.reply = randomID } }

// SecretSilent sends without a notification.
func SecretSilent() SecretOption { return func(o *secretOpts) { o.silent = true } }

func (c *Client) sendSecretLayer(ctx context.Context, id int32, build func(in, out int, rid int64) ([]byte, error)) (int64, error) {
	ch, err := c.secretChat(id)
	if err != nil {
		return 0, err
	}
	rid := int64(binary.LittleEndian.Uint64(randBytes(8)))
	payload, err := ch.Seal(func(in, out int) ([]byte, error) { return build(in, out, rid) })
	if err != nil {
		return 0, err
	}
	c.persistSecrets()
	_, err = c.secInvoke(ctx, TL("messages.sendEncrypted", "peer", inputEncrypted(ch), "random_id", rid, "data", payload))
	return rid, err
}

// SendSecret sends text in a ready secret chat and returns the message's random id.
func (c *Client) SendSecret(ctx context.Context, id int32, text string, opts ...SecretOption) (int64, error) {
	var so secretOpts
	for _, o := range opts {
		o(&so)
	}
	return c.sendSecretLayer(ctx, id, func(in, out int, rid int64) ([]byte, error) {
		return secret.TextMessage(in, out, rid, text, so.ttl, so.reply, so.silent), nil
	})
}

// SendSecretAction sends a service message such as typing or read receipts.
func (c *Client) SendSecretAction(ctx context.Context, id int32, a secret.Action) error {
	_, err := c.sendSecretLayer(ctx, id, func(in, out int, rid int64) ([]byte, error) {
		return secret.ServiceMessage(in, out, rid, a)
	})
	return err
}

// secretUpdates flattens an update container into the encryption updates it carries.
func secretUpdates(o *Object) []*Object {
	switch o.Name {
	case "updateEncryption", "updateNewEncryptedMessage":
		return []*Object{o}
	case "updateShort":
		if u := o.Obj("update"); u != nil {
			return secretUpdates(u)
		}
	case "updates", "updatesCombined":
		var out []*Object
		for _, u := range o.List("updates") {
			if uo, ok := u.(*Object); ok {
				out = append(out, secretUpdates(uo)...)
			}
		}
		return out
	}
	return nil
}

func (c *Client) handleSecretUpdate(ctx context.Context, u *Object) {
	switch u.Name {
	case "updateEncryption":
		c.handleEncryptedChat(ctx, u.Obj("chat"))
	case "updateNewEncryptedMessage":
		c.handleEncryptedMessage(ctx, u)
	}
}

func (c *Client) handleEncryptedChat(ctx context.Context, o *Object) {
	if o == nil {
		return
	}
	id := int32(o.Int("id"))
	switch o.Name {
	case "encryptedChatRequested":
		p, g, err := c.dhConfig(ctx)
		if err != nil {
			return
		}
		other := o.Int("admin_id")
		if other == c.selfID && c.selfID != 0 {
			other = o.Int("participant_id")
		}
		ch, err := secret.NewIncoming(id, o.Int("access_hash"), other, p, g, bytesOf(o.Get("g_a")))
		if err != nil {
			c.secInvoke(ctx, TL("messages.discardEncryption", "chat_id", id))
			return
		}
		c.secmu.Lock()
		s := c.sec()
		if _, dup := s.chats[id]; dup {
			c.secmu.Unlock()
			return
		}
		s.chats[id] = ch
		h := s.onReq
		c.secmu.Unlock()
		c.persistSecrets()
		if h != nil && h(ctx, SecretRequest{ChatID: id, UserID: other}) {
			c.AcceptSecretChat(ctx, id)
		}
	case "encryptedChat":
		ch, err := c.secretChat(id)
		if err != nil || ch.State() != secret.StateWaiting {
			return
		}
		p, _, err := c.dhConfig(ctx)
		if err != nil {
			return
		}
		if err := ch.Confirm(id, o.Int("access_hash"), p, bytesOf(o.Get("g_a_or_b")), o.Int("key_fingerprint")); err != nil {
			c.secInvoke(ctx, TL("messages.discardEncryption", "chat_id", id))
		}
		c.persistSecrets()
	case "encryptedChatDiscarded":
		c.secmu.Lock()
		ch := c.sec().chats[id]
		delete(c.sec().chats, id)
		c.secmu.Unlock()
		if ch != nil {
			ch.Discard()
			c.persistSecrets()
		}
	}
}

func (c *Client) handleEncryptedMessage(ctx context.Context, u *Object) {
	m := u.Obj("message")
	if m == nil || m.Name != "encryptedMessage" {
		return
	}
	c.smu.Lock()
	if q := i32(u.Int("qts")); q > c.state.qts {
		c.state.qts = q
	}
	qts := c.state.qts
	c.smu.Unlock()
	id := int32(m.Int("chat_id"))
	ch, err := c.secretChat(id)
	if err != nil {
		return
	}
	d, err := ch.Open(bytesOf(m.Get("bytes")))
	var gap *secret.GapError
	switch {
	case err == nil:
	case errors.As(err, &gap):
		// Ask the other side to send what we missed. Fire and forget.
		a := secret.Action{Kind: "resend", StartSeq: gap.From, EndSeq: gap.To}
		go c.SendSecretAction(ctx, id, a)
		return
	case errors.Is(err, secret.ErrAbort):
		c.DiscardSecretChat(ctx, id)
		return
	default:
		return // duplicate, tampered or undecodable: drop
	}
	c.persistSecrets()
	if qts != 0 {
		go c.secInvoke(ctx, TL("messages.receivedQueue", "max_qts", qts))
	}
	sm := &SecretMessage{ChatID: id, UserID: ch.UserID, RandomID: d.RandomID, Text: d.Text, TTL: d.TTL,
		HasMedia: d.HasMedia, Silent: d.Silent, ReplyToID: d.ReplyToID, Date: time.Unix(m.Int("date"), 0)}
	if d.Service != nil {
		sm.Service, sm.Action = d.Service.Kind, d.Service
	}
	c.secmu.Lock()
	hs := append([]func(context.Context, *SecretMessage){}, c.sec().onMsg...)
	c.secmu.Unlock()
	for _, h := range hs {
		go func(h func(context.Context, *SecretMessage)) {
			defer func() {
				if r := recover(); r != nil {
					fmt.Fprintf(os.Stderr, "gogram: secret handler panic: %v\n", r)
				}
			}()
			h(ctx, sm)
		}(h)
	}
}
