package mtproto

import (
	"github.com/shamilhabeebnelli/go-gram/tl"

	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/x509"
	"encoding/binary"
	"encoding/pem"
	"errors"
	"math/big"
	"math/bits"
)

// aesIGE encrypts or decrypts data (a multiple of 16 bytes) with AES-256 in IGE mode.
// iv is 32 bytes: the first 16 chain the ciphertext, the last 16 chain the plaintext.
func aesIGE(key, iv, data []byte, encrypt bool) ([]byte, error) {
	if len(data)%16 != 0 || len(iv) != 32 {
		return nil, errors.New("gogram: bad IGE input size")
	}
	blk, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	out := make([]byte, len(data))
	y := append([]byte(nil), iv[:16]...) // previous ciphertext (encrypt) / previous ciphertext (decrypt)
	x := append([]byte(nil), iv[16:]...) // previous plaintext
	tmp := make([]byte, 16)
	for i := 0; i < len(data); i += 16 {
		in := data[i : i+16]
		if encrypt {
			for j := range tmp {
				tmp[j] = in[j] ^ y[j]
			}
			blk.Encrypt(tmp, tmp)
			for j := range tmp {
				tmp[j] ^= x[j]
			}
			copy(out[i:], tmp)
			copy(x, in)
			copy(y, tmp)
		} else {
			for j := range tmp {
				tmp[j] = in[j] ^ x[j]
			}
			blk.Decrypt(tmp, tmp)
			for j := range tmp {
				tmp[j] ^= y[j]
			}
			copy(out[i:], tmp)
			copy(y, in)
			copy(x, tmp)
		}
	}
	return out, nil
}

func sha1sum(parts ...[]byte) []byte {
	h := sha1.New()
	for _, p := range parts {
		h.Write(p)
	}
	return h.Sum(nil)
}

// Sha256Sum hashes the concatenation of parts with SHA-256.
func Sha256Sum(parts ...[]byte) []byte { return sha256sum(parts...) }

func sha256sum(parts ...[]byte) []byte {
	h := sha256.New()
	for _, p := range parts {
		h.Write(p)
	}
	return h.Sum(nil)
}

// RandBytes returns n random bytes.
func RandBytes(n int) []byte { return randBytes(n) }

func randBytes(n int) []byte {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return b
}

func mulmod(a, b, m uint64) uint64 {
	hi, lo := bits.Mul64(a, b)
	_, r := bits.Div64(hi%m, lo, m)
	return r
}

func gcd(a, b uint64) uint64 {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}

// factorize splits pq (the product of two primes, up to 2^63) into p < q using Brent's Pollard rho.
func factorize(pq uint64) (uint64, uint64, error) {
	if pq%2 == 0 {
		return 2, pq / 2, nil
	}
	for c := uint64(1); c < 50; c++ {
		y, m := uint64(2), uint64(128)
		g, r, q := uint64(1), uint64(1), uint64(1)
		var x, ys uint64
		f := func(v uint64) uint64 { return (mulmod(v, v, pq) + c) % pq }
		for g == 1 {
			x = y
			for i := uint64(0); i < r; i++ {
				y = f(y)
			}
			for k := uint64(0); k < r && g == 1; k += m {
				ys = y
				lim := m
				if r-k < lim {
					lim = r - k
				}
				for i := uint64(0); i < lim; i++ {
					y = f(y)
					d := x - y
					if x < y {
						d = y - x
					}
					q = mulmod(q, d, pq)
				}
				g = gcd(q, pq)
			}
			r *= 2
		}
		if g == pq {
			for {
				ys = f(ys)
				d := x - ys
				if x < ys {
					d = ys - x
				}
				g = gcd(d, pq)
				if g > 1 {
					break
				}
			}
		}
		if g != pq && g != 1 {
			p, q := g, pq/g
			if p > q {
				p, q = q, p
			}
			return p, q, nil
		}
	}
	return 0, 0, errors.New("gogram: cannot factorize pq")
}

func beBytes(n uint64) []byte {
	var b [8]byte
	binary.BigEndian.PutUint64(b[:], n)
	i := 0
	for i < 7 && b[i] == 0 {
		i++
	}
	return b[i:]
}

type serverKey struct {
	pub         *rsa.PublicKey
	fingerprint int64
	legacy      bool // true: SHA1 padding; false: RSA_PAD
}

func loadServerKeys() []serverKey {
	var ks []serverKey
	for i, p := range serverKeysPEM {
		blk, _ := pem.Decode([]byte(p))
		if blk == nil {
			continue
		}
		pub, err := x509.ParsePKCS1PublicKey(blk.Bytes)
		if err != nil {
			continue
		}
		var b []byte
		buf := new(bytesBuf)
		tl.PutBytes(&buf.Buffer, pub.N.Bytes())
		tl.PutBytes(&buf.Buffer, big.NewInt(int64(pub.E)).Bytes())
		b = sha1sum(buf.Bytes())
		ks = append(ks, serverKey{pub, int64(binary.LittleEndian.Uint64(b[12:20])), i >= 4})
	}
	return ks
}

// rsaPad implements RSA_PAD from the MTProto 2.0 key exchange.
func rsaPad(data []byte, pub *rsa.PublicKey) ([]byte, error) {
	if len(data) > 144 {
		return nil, errors.New("gogram: RSA_PAD data too long")
	}
	for {
		padded := append(append([]byte(nil), data...), randBytes(192-len(data))...)
		rev := make([]byte, 192)
		for i := range padded {
			rev[191-i] = padded[i]
		}
		tempKey := randBytes(32)
		withHash := append(rev, sha256sum(tempKey, padded)...)
		enc, err := aesIGE(tempKey, make([]byte, 32), withHash, true)
		if err != nil {
			return nil, err
		}
		h := sha256sum(enc)
		xored := make([]byte, 32)
		for i := range xored {
			xored[i] = tempKey[i] ^ h[i]
		}
		block := append(xored, enc...)
		m := new(big.Int).SetBytes(block)
		if m.Cmp(pub.N) >= 0 {
			continue
		}
		c := new(big.Int).Exp(m, big.NewInt(int64(pub.E)), pub.N)
		out := make([]byte, 256)
		c.FillBytes(out)
		return out, nil
	}
}

// MTProto 2.0 key derivation. x is 0 for client-to-server and 8 for server-to-client.
func deriveKeyIV(authKey, msgKey []byte, x int) (key, iv []byte) {
	a := sha256sum(msgKey, authKey[x:x+36])
	b := sha256sum(authKey[40+x:40+x+36], msgKey)
	key = append(append(append([]byte(nil), a[0:8]...), b[8:24]...), a[24:32]...)
	iv = append(append(append([]byte(nil), b[0:8]...), a[8:24]...), b[24:32]...)
	return
}

var _ cipher.Block

// rsaOld is the legacy SHA1-based RSA padding still used with the older server keys.
func rsaOld(data []byte, pub *rsa.PublicKey) ([]byte, error) {
	if len(data) > 235 {
		return nil, errors.New("gogram: data too long for legacy RSA")
	}
	// The padded value must stay below the modulus or the server rejects it;
	// reroll the random tail until it fits, as Android's implementation does.
	for i := 0; i < 64; i++ {
		blk := append(sha1sum(data), data...)
		blk = append(blk, randBytes(255-len(blk))...)
		m := new(big.Int).SetBytes(blk)
		if m.Cmp(pub.N) >= 0 {
			continue
		}
		c := new(big.Int).Exp(m, big.NewInt(int64(pub.E)), pub.N)
		out := make([]byte, 256)
		c.FillBytes(out)
		return out, nil
	}
	return nil, errors.New("gogram: could not fit data below the modulus")
}
