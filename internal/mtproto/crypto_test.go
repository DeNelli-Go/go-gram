package mtproto

import (
	"bytes"
	"math/big"
	"testing"
)

func TestAESIGERoundTripAndChaining(t *testing.T) {
	key := randBytes(32)
	iv := randBytes(32)
	pt := randBytes(64)
	ct, err := aesIGE(key, iv, pt, true)
	if err != nil {
		t.Fatal(err)
	}
	back, _ := aesIGE(key, iv, pt[:0], false)
	_ = back
	dec, _ := aesIGE(key, iv, ct, false)
	if !bytes.Equal(dec, pt) {
		t.Fatal("IGE round trip failed")
	}
	// IGE chains: changing the first plaintext block must change every later ciphertext block
	pt2 := append([]byte(nil), pt...)
	pt2[0] ^= 1
	ct2, _ := aesIGE(key, iv, pt2, true)
	for i := 0; i < 4; i++ {
		if bytes.Equal(ct[i*16:(i+1)*16], ct2[i*16:(i+1)*16]) {
			t.Fatalf("block %d did not change", i)
		}
	}
}

func TestFactorize(t *testing.T) {
	cases := [][2]uint64{{1229, 1231}, {2147483647, 2147483629}, {3037000493, 3037000453}, {1000000007, 998244353}}
	for _, c := range cases {
		pq := c[0] * c[1]
		p, q, err := factorize(pq)
		if err != nil {
			t.Fatal(err)
		}
		if p*q != pq || p >= q {
			t.Fatalf("bad split of %d: %d %d", pq, p, q)
		}
	}
	// 64-bit-ish size like the real server sends
	a, b := uint64(1470626003), uint64(1470626113)
	big1 := new(big.Int).SetUint64(a)
	big2 := new(big.Int).SetUint64(b)
	if !big1.ProbablyPrime(10) || !big2.ProbablyPrime(10) {
		t.Skip("test primes invalid")
	}
	p, q, err := factorize(a * b)
	if err != nil || p != a || q != b {
		t.Fatalf("got %d %d %v", p, q, err)
	}
}

func TestServerKeysLoadWithKnownFingerprint(t *testing.T) {
	ks := loadServerKeys()
	if len(ks) < 3 {
		t.Fatalf("only %d keys parsed", len(ks))
	}
	found := false
	for _, k := range ks {
		if uint64(k.fingerprint) == 0xc3b42b026ce86b21 { // c3b42b026ce86b21, the production key
			found = true
		}
	}
	if !found {
		t.Fatal("production key fingerprint c3b42b026ce86b21 not found")
	}
}

func TestRSAPadShape(t *testing.T) {
	ks := loadServerKeys()
	out, err := rsaPad(randBytes(96), ks[0].pub)
	if err != nil || len(out) != 256 {
		t.Fatalf("rsaPad: %v len %d", err, len(out))
	}
}

func TestKeyDerivationDeterministic(t *testing.T) {
	ak := randBytes(256)
	mk := randBytes(16)
	k1, i1 := deriveKeyIV(ak, mk, 0)
	k2, i2 := deriveKeyIV(ak, mk, 0)
	k3, _ := deriveKeyIV(ak, mk, 8)
	if !bytes.Equal(k1, k2) || !bytes.Equal(i1, i2) || bytes.Equal(k1, k3) || len(k1) != 32 || len(i1) != 32 {
		t.Fatal("derivation not deterministic or direction not mixed in")
	}
}
