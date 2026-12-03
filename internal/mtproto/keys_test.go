package mtproto

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"math/big"
	"testing"
)

// The fingerprints Telegram's servers announce for their published keys,
// computed as the last 8 bytes (little-endian) of SHA-1 over the TL-serialized
// modulus and exponent. The first four take RSA_PAD, the rest legacy SHA-1.
var wantKeys = []struct {
	fp     uint64
	legacy bool
}{
	{0x0bc35f3509f7b7a5, false},
	{0x15ae5fa8b5529542, false},
	{0xaeae98e13cd7f94f, false},
	{0x5a181b2235057d98, false},
	{0xc3b42b026ce86b21, true},
	{0x9a996a1db11c729b, true},
	{0xb05b2a6f70cdea78, true},
	{0x71e025b6c76033e3, true},
}

func TestServerKeys(t *testing.T) {
	ks := loadServerKeys()
	if len(ks) != len(wantKeys) {
		t.Fatalf("got %d keys, want %d", len(ks), len(wantKeys))
	}
	for i, w := range wantKeys {
		if uint64(ks[i].fingerprint) != w.fp {
			t.Errorf("key %d: fingerprint %016x, want %016x", i, uint64(ks[i].fingerprint), w.fp)
		}
		if ks[i].legacy != w.legacy {
			t.Errorf("key %d: legacy=%v, want %v", i, ks[i].legacy, w.legacy)
		}
		if ks[i].pub.N.BitLen() != 2048 {
			t.Errorf("key %d: %d-bit modulus", i, ks[i].pub.N.BitLen())
		}
	}
}

// rsaUnpad reverses rsaPad for tests, using the server's private key.
func rsaUnpad(block []byte, priv *rsa.PrivateKey) ([]byte, error) {
	m := new(big.Int).SetBytes(block)
	p := new(big.Int).Exp(m, priv.D, priv.N)
	dec := make([]byte, 256)
	p.FillBytes(dec)
	xored, enc := dec[:32], dec[32:]
	tempKey := make([]byte, 32)
	h := sha256sum(enc)
	for i := range tempKey {
		tempKey[i] = xored[i] ^ h[i]
	}
	withHash, err := aesIGE(tempKey, make([]byte, 32), enc, false)
	if err != nil {
		return nil, err
	}
	rev, digest := withHash[:192], withHash[192:]
	padded := make([]byte, 192)
	for i := range padded {
		padded[191-i] = rev[i]
	}
	if !bytes.Equal(digest, sha256sum(tempKey, padded)) {
		return nil, errTest("RSA_PAD hash mismatch")
	}
	return padded, nil
}

type errTest string

func (e errTest) Error() string { return string(e) }

func TestRSAPadRoundTrip(t *testing.T) {
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	data := []byte("pq inner data: nonce, server nonce, pq and fingerprints")
	enc, err := rsaPad(data, &priv.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	if len(enc) != 256 {
		t.Fatalf("block %d", len(enc))
	}
	padded, err := rsaUnpad(enc, priv)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(padded[:len(data)], data) {
		t.Fatal("data did not survive RSA_PAD round trip")
	}
}

func TestRSAOldRoundTrip(t *testing.T) {
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	data := []byte("legacy inner data")
	enc, err := rsaOld(data, &priv.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	m := new(big.Int).SetBytes(enc)
	p := new(big.Int).Exp(m, priv.D, priv.N)
	dec := make([]byte, 256)
	p.FillBytes(dec)
	blk := bytes.TrimLeft(dec, "\x00")
	if !bytes.Equal(blk[:20], sha1sum(data)) || !bytes.Equal(blk[20:20+len(data)], data) {
		t.Fatal("legacy padding broken")
	}
}
