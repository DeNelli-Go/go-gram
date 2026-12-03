package secret

import (
	"bytes"
	"encoding/hex"
	"errors"
	"math/big"
	"testing"
)

const primeHex = "C71CAEB9C6B1C9048E6C522F70F13F73980D40238E3E21C14934D037563D930F48198A0AA7C14058229493D22530F4DBFA336F6E0AC925139543AED44CCE7C3720FD51F69458705AC68CD4FE6B6B13ABDC9746512969328454F18FAF8C595F642477FE96BB2A941D5BCD1D4AC8CC49880708FA9B378E3C4F3A9060BEE67CF9A4A4A695811051907E162753B56B0F6B410DBA74D8A84B2A14B3144E0EF1284754FD17ED950D5965B4B9DD46582DB1178D169C6BC465B0D6FF9CA3928FEF5B9AE4E418FC15E83EBEA0F87FA9FF5EED70050DED2849F47BF959D956850CE929851F0D8115F635B105EE2E4E15D04B2454BF6F4FADF034B10403119CD8E3B92FCC5B"

func params(t *testing.T) ([]byte, int) {
	t.Helper()
	p, _ := new(big.Int).SetString(primeHex, 16)
	for _, g := range []int{2, 3, 4, 5, 6, 7} {
		if CheckParams(p.Bytes(), g) == nil {
			return p.Bytes(), g
		}
	}
	t.Fatal("no valid generator for the test prime")
	return nil, 0
}

func TestFingerprintVector(t *testing.T) {
	var k [KeySize]byte
	for i := range k {
		k[i] = byte(i)
	}
	// Computed independently with Python: struct.unpack('<q', sha1(key)[-8:]).
	if got := Fingerprint(&k); got != -3972359982579920590 {
		t.Fatalf("fingerprint %d", got)
	}
}

func TestKeyScheduleVector(t *testing.T) {
	var k [KeySize]byte
	for i := range k {
		k[i] = byte(i)
	}
	mk := make([]byte, 16)
	for i := range mk {
		mk[i] = byte(100 + i)
	}
	want := map[int][2]string{
		0: {"d9aae4a5c4ff018239c0733db44a8a51c5c188b8dfc0df350f270b9206b16208", "2d702f30e5306a5c0cfbc8baa20ba3aebd7268f29a3244e70f55a704cd16d992"},
		8: {"71dfdcf2114c69315a5ebfd836e88f55dd64937ef04206428fccd2d7ad58959a", "dd9d9e6e16bf9f51252a8125b9ac54b3aec76024b4260d44a5de711087d15975"},
	}
	for x, w := range want {
		ak, iv := deriveKeyIV(&k, mk, x)
		if hex.EncodeToString(ak) != w[0] || hex.EncodeToString(iv) != w[1] {
			t.Fatalf("x=%d: key %x iv %x", x, ak, iv)
		}
	}
}

func TestDHAgreement(t *testing.T) {
	p, g := params(t)
	a, b := NewExponent(), NewExponent()
	ga, gb := Public(p, g, a), Public(p, g, b)
	if err := CheckPublic(p, ga); err != nil {
		t.Fatal(err)
	}
	ka, kb := SharedKey(p, gb, a), SharedKey(p, ga, b)
	if ka != kb {
		t.Fatal("shared keys differ")
	}
	if Fingerprint(&ka) != Fingerprint(&kb) {
		t.Fatal("fingerprints differ")
	}
}

func TestCheckPublicRejects(t *testing.T) {
	p, _ := params(t)
	pp := new(big.Int).SetBytes(p)
	bad := [][]byte{
		big.NewInt(1).Bytes(),
		new(big.Int).Sub(pp, big.NewInt(1)).Bytes(),
		big.NewInt(12345).Bytes(),                    // below 2^(2048-64)
		new(big.Int).Sub(pp, big.NewInt(99)).Bytes(), // too close to p
	}
	for i, v := range bad {
		if CheckPublic(p, v) == nil {
			t.Fatalf("case %d accepted", i)
		}
	}
}

func TestCheckParamsRejects(t *testing.T) {
	p, g := params(t)
	if CheckParams(p, 9) == nil {
		t.Fatal("generator 9 accepted")
	}
	if CheckParams(append([]byte(nil), p[:len(p)-1]...), g) == nil {
		t.Fatal("short prime accepted")
	}
	even := append([]byte(nil), p...)
	even[len(even)-1] &^= 1
	if CheckParams(even, g) == nil {
		t.Fatal("even prime accepted")
	}
}

func TestEncryptRoundTripBothDirections(t *testing.T) {
	var k [KeySize]byte
	for i := range k {
		k[i] = byte(i*7 + 3)
	}
	msg := TextMessage(1, 0, 42, "hello secret", 0, 0, false)
	for _, orig := range []bool{true, false} {
		ct, err := Encrypt(&k, orig, msg)
		if err != nil {
			t.Fatal(err)
		}
		if (len(ct)-24)%16 != 0 || len(ct)-24 < 4+len(msg)+12 {
			t.Fatalf("bad ciphertext length %d", len(ct))
		}
		pt, err := Decrypt(&k, orig, ct)
		if err != nil || !bytes.Equal(pt, msg) {
			t.Fatalf("round trip failed: %v", err)
		}
		if _, err := Decrypt(&k, !orig, ct); err == nil {
			t.Fatal("wrong direction decrypted")
		}
	}
}

func TestDecryptRejectsTampering(t *testing.T) {
	var k [KeySize]byte
	k[0], k[100] = 1, 2
	ct, _ := Encrypt(&k, true, TextMessage(0, 1, 7, "x", 0, 0, false))
	for _, i := range []int{3, 10, 30, len(ct) - 1} {
		c := append([]byte(nil), ct...)
		c[i] ^= 0x40
		if _, err := Decrypt(&k, true, c); err == nil {
			t.Fatalf("flip at %d accepted", i)
		}
	}
	if _, err := Decrypt(&k, true, ct[:30]); err == nil {
		t.Fatal("truncated accepted")
	}
	var other [KeySize]byte
	other[0] = 9
	if _, err := Decrypt(&other, true, ct); !errors.Is(err, ErrFingerprint) {
		t.Fatalf("other key: %v", err)
	}
}

func TestWireRoundTrip(t *testing.T) {
	long := string(bytes.Repeat([]byte("é"), 400)) // longer than 253 bytes: 4 byte TL length
	b := TextMessage(3, 5, -77, long, 30, 99, true)
	d, err := Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	if d.Text != long || d.RandomID != -77 || d.TTL != 30 || d.ReplyToID != 99 || !d.Silent || d.InSeqNo != 3 || d.OutSeqNo != 5 || d.Layer != Layer {
		t.Fatalf("%+v", d)
	}
	for _, a := range []Action{
		{Kind: "resend", StartSeq: 4, EndSeq: 8},
		{Kind: "notify_layer", Layer: 73},
		{Kind: "typing", Typing: true},
		{Kind: "read", IDs: []int64{1, -2, 3}},
		{Kind: "delete", IDs: []int64{9}},
		{Kind: "screenshot", IDs: []int64{5, 6}},
		{Kind: "flush"}, {Kind: "ttl", TTL: 60}, {Kind: "noop"},
	} {
		sb, err := ServiceMessage(1, 2, 11, a)
		if err != nil {
			t.Fatal(a.Kind, err)
		}
		d, err := Parse(sb)
		if err != nil || d.Service == nil || d.Service.Kind != a.Kind {
			t.Fatalf("%s: %v %+v", a.Kind, err, d)
		}
		if a.Kind == "read" && len(d.Service.IDs) != 3 {
			t.Fatal("ids lost")
		}
		if a.Kind == "resend" && (d.Service.StartSeq != 4 || d.Service.EndSeq != 8) {
			t.Fatal("range lost")
		}
	}
	if _, err := ServiceMessage(0, 0, 1, Action{Kind: "bogus"}); err == nil {
		t.Fatal("bogus action encoded")
	}
	if _, err := Parse(b[:20]); err == nil {
		t.Fatal("truncated layer parsed")
	}
}

// pair builds two ready chats through the full handshake.
func pair(t *testing.T) (a, b *Chat) {
	t.Helper()
	p, g := params(t)
	a, ga, err := NewRequest(p, g, 222)
	if err != nil {
		t.Fatal(err)
	}
	if a.State() != StateWaiting {
		t.Fatal("initiator should be waiting")
	}
	b, err = NewIncoming(5, 777, 111, p, g, ga)
	if err != nil {
		t.Fatal(err)
	}
	if b.State() != StateRequested {
		t.Fatal("recipient should be requested")
	}
	gb, fp, err := b.Accept(p, g)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Confirm(5, 777, p, gb, fp); err != nil {
		t.Fatal(err)
	}
	if a.State() != StateReady || b.State() != StateReady || a.Fingerprint() != b.Fingerprint() {
		t.Fatal("handshake did not converge")
	}
	return a, b
}

func send(t *testing.T, c *Chat, text string) []byte {
	t.Helper()
	p, err := c.Seal(func(in, out int) ([]byte, error) {
		return TextMessage(in, out, int64(len(text)), text, 0, 0, false), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestHandshakeAndConversation(t *testing.T) {
	a, b := pair(t)
	for i, text := range []string{"one", "two", "three"} {
		d, err := b.Open(send(t, a, text))
		if err != nil || d.Text != text {
			t.Fatalf("a->b %d: %v %+v", i, err, d)
		}
		d, err = a.Open(send(t, b, "re "+text))
		if err != nil || d.Text != "re "+text {
			t.Fatalf("b->a %d: %v", i, err)
		}
	}
}

func TestStateMachineRejectsBadTransitions(t *testing.T) {
	p, g := params(t)
	a, ga, _ := NewRequest(p, g, 1)
	if _, _, err := a.Accept(p, g); !errors.Is(err, ErrState) {
		t.Fatalf("accept on waiting: %v", err)
	}
	if _, err := a.Seal(func(i, o int) ([]byte, error) { return nil, nil }); !errors.Is(err, ErrState) {
		t.Fatal("seal before ready")
	}
	if _, err := a.Open([]byte("x")); !errors.Is(err, ErrState) {
		t.Fatal("open before ready")
	}
	b, _ := NewIncoming(1, 2, 3, p, g, ga)
	if err := b.Confirm(1, 2, p, ga, 0); !errors.Is(err, ErrState) {
		t.Fatal("confirm on requested")
	}
	b.Discard()
	if _, _, err := b.Accept(p, g); !errors.Is(err, ErrState) || b.State() != StateDiscarded {
		t.Fatal("accept after discard")
	}
	if _, err := NewIncoming(1, 2, 3, p, g, []byte{1, 2, 3}); err == nil {
		t.Fatal("tiny g_a accepted")
	}
}

func TestFingerprintMismatchDiscards(t *testing.T) {
	p, g := params(t)
	a, ga, _ := NewRequest(p, g, 1)
	b, _ := NewIncoming(1, 2, 3, p, g, ga)
	gb, fp, _ := b.Accept(p, g)
	if err := a.Confirm(1, 2, p, gb, fp+1); !errors.Is(err, ErrFingerprint) {
		t.Fatalf("got %v", err)
	}
	if a.State() != StateDiscarded {
		t.Fatal("chat not discarded after mismatch")
	}
}

func TestSequenceDuplicateGapAndAbort(t *testing.T) {
	a, b := pair(t)
	m0, m1, m2 := send(t, a, "m0"), send(t, a, "m1"), send(t, a, "m2")
	if _, err := b.Open(m0); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Open(m0); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("replay: %v", err)
	}
	_, err := b.Open(m2) // m1 missing
	var gap *GapError
	if !errors.As(err, &gap) {
		t.Fatalf("expected gap, got %v", err)
	}
	// a initiated: its out_seq_no for m1 is 2*1+1 = 3, and m2 carries 5.
	if gap.From != 3 || gap.To != 3 {
		t.Fatalf("gap range %d..%d", gap.From, gap.To)
	}
	if _, err := b.Open(m1); err != nil {
		t.Fatalf("filling the gap: %v", err)
	}
	if _, err := b.Open(m2); err != nil {
		t.Fatalf("after the gap: %v", err)
	}
	// Reflection: a message b sent must not be accepted by b itself.
	own := send(t, b, "mine")
	if _, err := b.Open(own); err == nil {
		t.Fatal("own message accepted")
	}
}

func TestParityAbort(t *testing.T) {
	a, b := pair(t)
	// A message with the wrong out_seq_no parity must abort.
	bad, err := a.Seal(func(in, out int) ([]byte, error) { return TextMessage(in, out+1, 1, "x", 0, 0, false), nil })
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Open(bad); !errors.Is(err, ErrAbort) {
		t.Fatalf("got %v", err)
	}
}

func TestNotifyLayerRaisesRemote(t *testing.T) {
	a, b := pair(t)
	if b.RemoteLayer() != 46 {
		t.Fatal("initial remote layer")
	}
	p, _ := a.Seal(func(in, out int) ([]byte, error) {
		return ServiceMessage(in, out, 5, Action{Kind: "notify_layer", Layer: 101})
	})
	d, err := b.Open(p)
	if err != nil || d.Service == nil || b.RemoteLayer() != 101 {
		t.Fatalf("%v %v", err, b.RemoteLayer())
	}
}

func TestSnapshotRestore(t *testing.T) {
	a, b := pair(t)
	if _, err := b.Open(send(t, a, "before save")); err != nil {
		t.Fatal(err)
	}
	snap := b.Snapshot()
	b2, err := Restore(snap)
	if err != nil {
		t.Fatal(err)
	}
	if b2.State() != StateReady || b2.Fingerprint() != b.Fingerprint() {
		t.Fatal("restore lost state")
	}
	if d, err := b2.Open(send(t, a, "after restore")); err != nil || d.Text != "after restore" {
		t.Fatalf("restored chat cannot read: %v", err)
	}
	if _, err := b2.Open(send(t, a, "x")); err != nil {
		t.Fatal(err)
	}
	// waiting and requested chats survive a restart too
	p, g := params(t)
	w, ga, _ := NewRequest(p, g, 9)
	w2, err := Restore(w.Snapshot())
	if err != nil || w2.State() != StateWaiting {
		t.Fatal("waiting snapshot")
	}
	r, _ := NewIncoming(3, 4, 5, p, g, ga)
	r2, err := Restore(r.Snapshot())
	if err != nil || r2.State() != StateRequested {
		t.Fatal("requested snapshot")
	}
	if _, _, err := r2.Accept(p, g); err != nil {
		t.Fatalf("restored requested chat cannot accept: %v", err)
	}
	if _, err := Restore(Snapshot{State: StateReady, Key: "AAAA"}); err == nil {
		t.Fatal("short key restored")
	}
}
