package secret

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"math/big"

	"github.com/shamilhabeebnelli/go-gram/internal/mtproto"
)

// ErrBadMessage means an encrypted payload is malformed or failed its integrity check.
var ErrBadMessage = errors.New("secret: bad encrypted message")

// deriveKeyIV follows the MTProto 2.0 secret chat key schedule. x is 0 for
// messages sent by the chat's originator and 8 for the other direction.
func deriveKeyIV(key *[KeySize]byte, msgKey []byte, x int) (aesKey, iv []byte) {
	a := mtproto.Sha256Sum(msgKey, key[x:x+36])
	b := mtproto.Sha256Sum(key[40+x:40+x+36], msgKey)
	aesKey = append(append(append([]byte{}, a[0:8]...), b[8:24]...), a[24:32]...)
	iv = append(append(append([]byte{}, b[0:8]...), a[8:24]...), b[24:32]...)
	return
}

func randPad(dataLen int) []byte {
	// 12..1024 bytes, making the total a multiple of 16.
	n, _ := rand.Int(rand.Reader, big.NewInt(1013))
	pad := 12 + int(n.Int64())
	for (dataLen+pad)%16 != 0 {
		pad++
	}
	if pad > 1024 {
		pad -= 16
	}
	b := make([]byte, pad)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return b
}

// Encrypt seals a serialized decryptedMessageLayer for sending. fromOriginator
// says whether the local user created the chat. The result is the
// key fingerprint, the message key and the ciphertext, ready for sendEncrypted.
func Encrypt(key *[KeySize]byte, fromOriginator bool, layerBytes []byte) ([]byte, error) {
	data := make([]byte, 4, 4+len(layerBytes)+1024)
	binary.LittleEndian.PutUint32(data, uint32(len(layerBytes)))
	data = append(data, layerBytes...)
	data = append(data, randPad(len(data))...)
	x := 8
	if fromOriginator {
		x = 0
	}
	large := mtproto.Sha256Sum(key[88+x:88+x+32], data)
	msgKey := large[8:24]
	ak, iv := deriveKeyIV(key, msgKey, x)
	ct, err := mtproto.AESIGE(ak, iv, data, true)
	if err != nil {
		return nil, err
	}
	out := make([]byte, 8, 8+16+len(ct))
	binary.LittleEndian.PutUint64(out, uint64(Fingerprint(key)))
	out = append(out, msgKey...)
	return append(out, ct...), nil
}

// Decrypt opens a payload received from the other side. fromOriginator says
// whether the sender created the chat. It checks the fingerprint and the
// message key before returning the serialized decryptedMessageLayer.
func Decrypt(key *[KeySize]byte, fromOriginator bool, payload []byte) ([]byte, error) {
	if len(payload) < 24+16 || (len(payload)-24)%16 != 0 {
		return nil, ErrBadMessage
	}
	if int64(binary.LittleEndian.Uint64(payload)) != Fingerprint(key) {
		return nil, ErrFingerprint
	}
	msgKey := payload[8:24]
	x := 8
	if fromOriginator {
		x = 0
	}
	ak, iv := deriveKeyIV(key, msgKey, x)
	data, err := mtproto.AESIGE(ak, iv, payload[24:], false)
	if err != nil {
		return nil, err
	}
	large := mtproto.Sha256Sum(key[88+x:88+x+32], data)
	if string(large[8:24]) != string(msgKey) {
		return nil, ErrBadMessage
	}
	n := int(binary.LittleEndian.Uint32(data))
	if n < 0 || 4+n > len(data) || len(data)-4-n < 12 || len(data)-4-n > 1024 {
		return nil, ErrBadMessage
	}
	return data[4 : 4+n], nil
}
