// Package secret implements Telegram secret chats: the Diffie-Hellman key
// exchange, the MTProto 2.0 end-to-end message layer, sequence numbers and a
// small state machine. It does no network I/O; the gogram client drives it.
package secret

import (
	"crypto/rand"
	"errors"
	"math/big"

	"github.com/shamilhabeebnelli/go-gram/internal/mtproto"
)

// KeySize is the length of the shared secret chat key in bytes.
const KeySize = 256

var (
	// ErrBadDH means the server sent unusable Diffie-Hellman parameters or a public value out of range.
	ErrBadDH = errors.New("secret: bad Diffie-Hellman parameters")
	// ErrFingerprint means the shared key does not match the fingerprint the other side sent.
	ErrFingerprint = errors.New("secret: key fingerprint mismatch")
)

var one = big.NewInt(1)

// CheckParams verifies that p is a safe 2048-bit prime and g generates the
// right subgroup, as Telegram requires before any key is derived.
func CheckParams(p []byte, g int) error {
	if !mtproto.IsSafePrimeOK(new(big.Int).SetBytes(p), int64(g)) {
		return ErrBadDH
	}
	return nil
}

// NewExponent returns a fresh random 2048-bit private exponent.
func NewExponent() []byte {
	b := make([]byte, KeySize)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return b
}

// Public computes g^x mod p as a 256 byte big-endian number.
func Public(p []byte, g int, x []byte) []byte {
	r := new(big.Int).Exp(big.NewInt(int64(g)), new(big.Int).SetBytes(x), new(big.Int).SetBytes(p))
	return pad(r)
}

// CheckPublic makes sure a public value g_a or g_b is inside the safe range:
// greater than 1, smaller than p-1, and at least 2^(2048-64) away from both ends.
func CheckPublic(p, v []byte) error {
	pp, vv := new(big.Int).SetBytes(p), new(big.Int).SetBytes(v)
	margin := new(big.Int).Lsh(one, 2048-64)
	lo := margin
	hi := new(big.Int).Sub(pp, margin)
	if vv.Cmp(one) <= 0 || vv.Cmp(new(big.Int).Sub(pp, one)) >= 0 || vv.Cmp(lo) < 0 || vv.Cmp(hi) > 0 {
		return ErrBadDH
	}
	return nil
}

// SharedKey computes peerPublic^x mod p, left-padded with zeros to 256 bytes.
func SharedKey(p, peerPublic, x []byte) [KeySize]byte {
	r := new(big.Int).Exp(new(big.Int).SetBytes(peerPublic), new(big.Int).SetBytes(x), new(big.Int).SetBytes(p))
	var k [KeySize]byte
	copy(k[:], pad(r))
	return k
}

func pad(n *big.Int) []byte {
	out := make([]byte, KeySize)
	b := n.Bytes()
	copy(out[KeySize-len(b):], b)
	return out
}

// Fingerprint is the signed 64-bit value Telegram uses to check both sides
// derived the same key: the low 64 bits of SHA-1(key), read little-endian.
func Fingerprint(key *[KeySize]byte) int64 {
	h := mtproto.SHA1Sum(key[:])
	var v uint64
	for i := 7; i >= 0; i-- {
		v = v<<8 | uint64(h[12+i])
	}
	return int64(v)
}
