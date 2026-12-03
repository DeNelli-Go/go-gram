package secret

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
)

// TL constructor ids from Telegram's end-to-end schema.
const (
	idLayer          = 0x1be31789
	idMessage73      = 0x91cc4674
	idMessage45      = 0x36b091de
	idMessage17      = 0x204d3878
	idService17      = 0x73164160
	idMediaEmpty     = 0x089f5c4a
	idActResend      = 0x511110b0
	idActNotifyLayer = 0xf3048883
	idActTyping      = 0xccb27641
	idActRead        = 0x0c4f40be
	idActDelete      = 0x65614304
	idActScreenshot  = 0x8ac1f475
	idActFlush       = 0x6719e45c
	idActSetTTL      = 0xa1733aec
	idActNoop        = 0xa82fdd63
	idActRequestKey  = 0xf3c9611b
	idActAcceptKey   = 0x6fe1735b
	idActAbortKey    = 0xdd05ec6b
	idActCommitKey   = 0xec2e0b9b
	idVector         = 0x1cb5c415
	idTypingAction   = 0x16bf744e
	idCancelAction   = 0xfd5ec8f5
	flagSilent       = 1 << 5
	flagReply        = 1 << 3
	flagEntities     = 1 << 7
	flagMedia        = 1 << 9
	flagViaBot       = 1 << 11
	flagGrouped      = 1 << 17
	flagNoWebpage    = 1 << 1
	// Layer is the secret chat layer this package speaks when sending.
	Layer = 73
)

// ErrUnsupported marks a constructor this package cannot decode.
var ErrUnsupported = errors.New("secret: unsupported constructor")

// Action is a decoded service message.
type Action struct {
	Kind string // resend, notify_layer, typing, read, delete, screenshot, flush, ttl, noop, request_key, accept_key, abort_key, commit_key
	// Fields used depending on Kind.
	Layer            int
	StartSeq, EndSeq int
	IDs              []int64 // read, delete, screenshot
	TTL              int
	Typing           bool
	ExchangeID       int64
	KeyFingerprint   int64
	GA, GB           []byte
}

// Decoded is one message after the layer wrapper is removed.
type Decoded struct {
	Layer    int
	InSeqNo  int // wire value, parity included
	OutSeqNo int
	RandomID int64
	// Text messages.
	Text      string
	TTL       int
	Silent    bool
	ReplyToID int64 // random id of the replied-to message, 0 if none
	HasMedia  bool  // media present; this package does not decode it
	Service   *Action
}

type writer struct{ b []byte }

func (w *writer) u32(v uint32) { w.b = binary.LittleEndian.AppendUint32(w.b, v) }
func (w *writer) i32(v int)    { w.u32(uint32(int32(v))) }
func (w *writer) i64(v int64)  { w.b = binary.LittleEndian.AppendUint64(w.b, uint64(v)) }
func (w *writer) bytes(p []byte) {
	if len(p) < 254 {
		w.b = append(w.b, byte(len(p)))
	} else {
		w.b = append(w.b, 254, byte(len(p)), byte(len(p)>>8), byte(len(p)>>16))
	}
	w.b = append(w.b, p...)
	for len(w.b)%4 != 0 {
		w.b = append(w.b, 0)
	}
}

type reader struct {
	b   []byte
	err error
}

func (r *reader) take(n int) []byte {
	if r.err != nil || n < 0 || len(r.b) < n {
		r.err = ErrBadMessage
		return nil
	}
	v := r.b[:n]
	r.b = r.b[n:]
	return v
}
func (r *reader) u32() uint32 {
	v := r.take(4)
	if v == nil {
		return 0
	}
	return binary.LittleEndian.Uint32(v)
}
func (r *reader) i32() int { return int(int32(r.u32())) }
func (r *reader) i64() int64 {
	v := r.take(8)
	if v == nil {
		return 0
	}
	return int64(binary.LittleEndian.Uint64(v))
}
func (r *reader) bytes() []byte {
	h := r.take(1)
	if h == nil {
		return nil
	}
	n, hdr := int(h[0]), 1
	if n == 254 {
		l := r.take(3)
		if l == nil {
			return nil
		}
		n, hdr = int(l[0])|int(l[1])<<8|int(l[2])<<16, 4
	}
	v := r.take(n)
	if pad := (4 - (hdr+n)%4) % 4; pad > 0 {
		r.take(pad)
	}
	return v
}

func randomBytes(n int) []byte {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return b
}

func wrapLayer(inSeq, outSeq int, inner []byte) []byte {
	w := &writer{}
	w.u32(idLayer)
	w.bytes(randomBytes(15))
	w.i32(Layer)
	w.i32(inSeq)
	w.i32(outSeq)
	w.b = append(w.b, inner...)
	return w.b
}

// TextMessage serializes a decryptedMessageLayer holding a plain text message.
func TextMessage(inSeq, outSeq int, randomID int64, text string, ttl int, replyTo int64, silent bool) []byte {
	w := &writer{}
	w.u32(idMessage73)
	flags := 0
	if silent {
		flags |= flagSilent
	}
	if replyTo != 0 {
		flags |= flagReply
	}
	w.i32(flags)
	w.i64(randomID)
	w.i32(ttl)
	w.bytes([]byte(text))
	if replyTo != 0 {
		w.i64(replyTo)
	}
	return wrapLayer(inSeq, outSeq, w.b)
}

// ServiceMessage serializes a decryptedMessageLayer holding a service action.
func ServiceMessage(inSeq, outSeq int, randomID int64, a Action) ([]byte, error) {
	w := &writer{}
	w.u32(idService17)
	w.i64(randomID)
	switch a.Kind {
	case "resend":
		w.u32(idActResend)
		w.i32(a.StartSeq)
		w.i32(a.EndSeq)
	case "notify_layer":
		w.u32(idActNotifyLayer)
		w.i32(a.Layer)
	case "typing":
		w.u32(idActTyping)
		if a.Typing {
			w.u32(idTypingAction)
		} else {
			w.u32(idCancelAction)
		}
	case "read", "delete", "screenshot":
		id := map[string]uint32{"read": idActRead, "delete": idActDelete, "screenshot": idActScreenshot}[a.Kind]
		w.u32(id)
		w.u32(idVector)
		w.u32(uint32(len(a.IDs)))
		for _, v := range a.IDs {
			w.i64(v)
		}
	case "flush":
		w.u32(idActFlush)
	case "ttl":
		w.u32(idActSetTTL)
		w.i32(a.TTL)
	case "noop":
		w.u32(idActNoop)
	default:
		return nil, ErrUnsupported
	}
	return wrapLayer(inSeq, outSeq, w.b), nil
}

// Parse decodes a serialized decryptedMessageLayer.
func Parse(b []byte) (*Decoded, error) {
	r := &reader{b: b}
	if r.u32() != idLayer {
		return nil, ErrUnsupported
	}
	r.bytes() // random_bytes
	d := &Decoded{Layer: r.i32(), InSeqNo: r.i32(), OutSeqNo: r.i32()}
	if r.err != nil {
		return nil, r.err
	}
	switch id := r.u32(); id {
	case idMessage73, idMessage45:
		flags := r.i32()
		d.RandomID = r.i64()
		d.TTL = r.i32()
		d.Text = string(r.bytes())
		d.Silent = flags&flagSilent != 0
		if flags&flagMedia != 0 {
			d.HasMedia = true
			return d, r.err // media, entities and what follows are not decoded
		}
		if flags&flagEntities != 0 {
			return d, r.err
		}
		if flags&flagViaBot != 0 {
			r.bytes()
		}
		if flags&flagReply != 0 {
			d.ReplyToID = r.i64()
		}
	case idMessage17:
		d.RandomID = r.i64()
		d.TTL = r.i32()
		d.Text = string(r.bytes())
		d.HasMedia = r.u32() != idMediaEmpty
	case idService17:
		d.RandomID = r.i64()
		a, err := parseAction(r)
		if err != nil {
			return nil, err
		}
		d.Service = a
	default:
		return nil, ErrUnsupported
	}
	if r.err != nil {
		return nil, r.err
	}
	return d, nil
}

func parseAction(r *reader) (*Action, error) {
	a := &Action{}
	switch id := r.u32(); id {
	case idActResend:
		a.Kind, a.StartSeq, a.EndSeq = "resend", r.i32(), r.i32()
	case idActNotifyLayer:
		a.Kind, a.Layer = "notify_layer", r.i32()
	case idActTyping:
		a.Kind = "typing"
		a.Typing = r.u32() == idTypingAction
	case idActRead, idActDelete, idActScreenshot:
		a.Kind = map[uint32]string{idActRead: "read", idActDelete: "delete", idActScreenshot: "screenshot"}[id]
		if r.u32() != idVector {
			return nil, ErrBadMessage
		}
		n := int(r.u32())
		if n < 0 || n > len(r.b)/8 {
			return nil, ErrBadMessage
		}
		for i := 0; i < n; i++ {
			a.IDs = append(a.IDs, r.i64())
		}
	case idActFlush:
		a.Kind = "flush"
	case idActSetTTL:
		a.Kind, a.TTL = "ttl", r.i32()
	case idActNoop:
		a.Kind = "noop"
	case idActRequestKey:
		a.Kind, a.ExchangeID, a.GA = "request_key", r.i64(), r.bytes()
	case idActAcceptKey:
		a.Kind, a.ExchangeID, a.GB, a.KeyFingerprint = "accept_key", r.i64(), r.bytes(), r.i64()
	case idActAbortKey:
		a.Kind, a.ExchangeID = "abort_key", r.i64()
	case idActCommitKey:
		a.Kind, a.ExchangeID, a.KeyFingerprint = "commit_key", r.i64(), r.i64()
	default:
		return nil, ErrUnsupported
	}
	if r.err != nil {
		return nil, r.err
	}
	return a, nil
}
