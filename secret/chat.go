package secret

import (
	"encoding/base64"
	"errors"
	"fmt"
	"sync"
)

// State is where a secret chat is in its life cycle.
type State string

const (
	StateNew       State = "new"       // nothing happened yet
	StateWaiting   State = "waiting"   // we sent requestEncryption and wait for the other side
	StateRequested State = "requested" // the other side asked, we have not answered
	StateReady     State = "ready"     // key agreed, messages can flow
	StateDiscarded State = "discarded" // closed by either side or by a failed check
)

var (
	// ErrState means an operation is not allowed in the chat's current state.
	ErrState = errors.New("secret: operation not allowed in this state")
	// ErrDuplicate means a message with an already seen sequence number arrived. Drop it.
	ErrDuplicate = errors.New("secret: duplicate message")
	// ErrAbort means the sequence numbers are inconsistent and the chat must be discarded.
	ErrAbort = errors.New("secret: inconsistent sequence numbers")
)

// GapError means messages are missing before the one that arrived. The caller
// can ask for them with a resend service message for the range From..To.
type GapError struct{ From, To int }

func (e *GapError) Error() string {
	return fmt.Sprintf("secret: missing messages %d..%d", e.From, e.To)
}

// Chat is one secret chat from the local side. It is safe for concurrent use.
type Chat struct {
	mu sync.Mutex

	ID         int32
	AccessHash int64
	UserID     int64
	Initiator  bool // the local user created the chat
	state      State
	exp        []byte // private exponent: a when we requested, b when we accepted
	ga         []byte // g_a received while in StateRequested
	key        [KeySize]byte
	fp         int64
	inRaw      int // messages received and processed
	outRaw     int // messages sent
	remote     int // highest layer the other side announced
}

// NewRequest starts a chat we initiate. It returns g_a for messages.requestEncryption.
func NewRequest(p []byte, g int, userID int64) (*Chat, []byte, error) {
	if err := CheckParams(p, g); err != nil {
		return nil, nil, err
	}
	c := &Chat{UserID: userID, Initiator: true, state: StateWaiting, exp: NewExponent(), remote: 46}
	return c, Public(p, g, c.exp), nil
}

// NewIncoming records a chat the other side asked for. It validates g_a.
func NewIncoming(id int32, accessHash, userID int64, p []byte, g int, ga []byte) (*Chat, error) {
	if err := CheckParams(p, g); err != nil {
		return nil, err
	}
	if err := CheckPublic(p, ga); err != nil {
		return nil, err
	}
	return &Chat{ID: id, AccessHash: accessHash, UserID: userID, state: StateRequested, ga: ga, remote: 46}, nil
}

// State returns the current state.
func (c *Chat) State() State { c.mu.Lock(); defer c.mu.Unlock(); return c.state }

// Fingerprint returns the key fingerprint, or 0 before the key exists.
func (c *Chat) Fingerprint() int64 { c.mu.Lock(); defer c.mu.Unlock(); return c.fp }

// Accept answers an incoming request. It returns g_b and the key fingerprint
// for messages.acceptEncryption.
func (c *Chat) Accept(p []byte, g int) (gb []byte, fingerprint int64, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state != StateRequested {
		return nil, 0, ErrState
	}
	if err := CheckParams(p, g); err != nil {
		return nil, 0, err
	}
	c.exp = NewExponent()
	c.key = SharedKey(p, c.ga, c.exp)
	c.fp = Fingerprint(&c.key)
	gb = Public(p, g, c.exp)
	c.state, c.ga = StateReady, nil
	return gb, c.fp, nil
}

// Confirm finishes a chat we initiated, using the encryptedChat update: g_b,
// the fingerprint the other side computed, and the chat's id and access hash.
// On a fingerprint mismatch the chat is discarded and ErrFingerprint returned.
func (c *Chat) Confirm(id int32, accessHash int64, p []byte, gb []byte, fingerprint int64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state != StateWaiting {
		return ErrState
	}
	if err := CheckPublic(p, gb); err != nil {
		c.state = StateDiscarded
		return err
	}
	k := SharedKey(p, gb, c.exp)
	if Fingerprint(&k) != fingerprint {
		c.state = StateDiscarded
		return ErrFingerprint
	}
	c.key, c.fp, c.ID, c.AccessHash = k, fingerprint, id, accessHash
	c.state = StateReady
	return nil
}

// Discard closes the chat locally. It is allowed in every state.
func (c *Chat) Discard() {
	c.mu.Lock()
	c.state = StateDiscarded
	c.key = [KeySize]byte{}
	c.exp = nil
	c.mu.Unlock()
}

func (c *Chat) xIn() int { // parity of in_seq_no on the wire (what we put in our messages)
	if c.Initiator {
		return 0
	}
	return 1
}
func (c *Chat) xOut() int { return 1 - c.xIn() }

// Seal builds and encrypts one outgoing message. build gets the wire values
// of in_seq_no and out_seq_no and returns the serialized layer; the counters
// advance only when encryption succeeds. It returns the payload for sendEncrypted.
func (c *Chat) Seal(build func(inSeq, outSeq int) ([]byte, error)) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state != StateReady {
		return nil, ErrState
	}
	layer, err := build(2*c.inRaw+c.xIn(), 2*c.outRaw+c.xOut())
	if err != nil {
		return nil, err
	}
	payload, err := Encrypt(&c.key, c.Initiator, layer)
	if err != nil {
		return nil, err
	}
	c.outRaw++
	return payload, nil
}

// Open decrypts one incoming payload and applies the sequence number rules.
// It returns ErrDuplicate for repeats, a *GapError when messages are missing
// (nothing is consumed), and ErrAbort when the numbers are inconsistent.
func (c *Chat) Open(payload []byte) (*Decoded, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state != StateReady {
		return nil, ErrState
	}
	layer, err := Decrypt(&c.key, !c.Initiator, payload)
	if err != nil {
		return nil, err
	}
	d, err := Parse(layer)
	if err != nil {
		return nil, err
	}
	// Parity: the sender's out_seq_no carries our xIn, their in_seq_no carries our xOut.
	if d.OutSeqNo&1 != c.xIn() || d.InSeqNo&1 != c.xOut() {
		return nil, ErrAbort
	}
	if d.InSeqNo>>1 > c.outRaw {
		return nil, ErrAbort
	}
	got := d.OutSeqNo >> 1
	switch {
	case got < c.inRaw:
		return nil, ErrDuplicate
	case got > c.inRaw:
		return nil, &GapError{From: 2*c.inRaw + c.xIn(), To: d.OutSeqNo - 2}
	}
	c.inRaw++
	if d.Layer > c.remote {
		c.remote = d.Layer
	}
	if d.Service != nil && d.Service.Kind == "notify_layer" && d.Service.Layer > c.remote {
		c.remote = d.Service.Layer
	}
	return d, nil
}

// RemoteLayer is the highest layer the other side has announced (46 at the start).
func (c *Chat) RemoteLayer() int { c.mu.Lock(); defer c.mu.Unlock(); return c.remote }

// Snapshot is the persistent form of a chat, for the session file.
type Snapshot struct {
	ID         int32  `json:"id"`
	AccessHash int64  `json:"access_hash"`
	UserID     int64  `json:"user_id"`
	Initiator  bool   `json:"initiator"`
	State      State  `json:"state"`
	Key        string `json:"key,omitempty"`      // base64, ready chats
	Exponent   string `json:"exponent,omitempty"` // base64, waiting chats only
	GA         string `json:"g_a,omitempty"`      // base64, requested chats only
	In         int    `json:"in"`
	Out        int    `json:"out"`
	Remote     int    `json:"remote_layer"`
}

// Snapshot captures the chat for saving.
func (c *Chat) Snapshot() Snapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := Snapshot{ID: c.ID, AccessHash: c.AccessHash, UserID: c.UserID, Initiator: c.Initiator,
		State: c.state, In: c.inRaw, Out: c.outRaw, Remote: c.remote}
	e := base64.StdEncoding.EncodeToString
	switch c.state {
	case StateReady:
		s.Key = e(c.key[:])
	case StateWaiting:
		s.Exponent = e(c.exp)
	case StateRequested:
		s.GA = e(c.ga)
	}
	return s
}

// Restore rebuilds a chat from a snapshot.
func Restore(s Snapshot) (*Chat, error) {
	c := &Chat{ID: s.ID, AccessHash: s.AccessHash, UserID: s.UserID, Initiator: s.Initiator,
		state: s.State, inRaw: s.In, outRaw: s.Out, remote: s.Remote}
	d := base64.StdEncoding.DecodeString
	switch s.State {
	case StateReady:
		k, err := d(s.Key)
		if err != nil || len(k) != KeySize {
			return nil, ErrBadMessage
		}
		copy(c.key[:], k)
		c.fp = Fingerprint(&c.key)
	case StateWaiting:
		x, err := d(s.Exponent)
		if err != nil || len(x) != KeySize {
			return nil, ErrBadMessage
		}
		c.exp = x
	case StateRequested:
		ga, err := d(s.GA)
		if err != nil || len(ga) == 0 {
			return nil, ErrBadMessage
		}
		c.ga = ga
	case StateDiscarded:
	default:
		return nil, ErrState
	}
	return c, nil
}
