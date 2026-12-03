package gogram

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
)

// An encrypted session file is: magic, kdf iterations (u32), salt (16),
// nonce (12), then AES-256-GCM of the session JSON. The magic and header are
// the additional data, so they cannot be altered without detection.
var sessionMagic = []byte("GGSESS1\n")

const (
	sessionKDFRounds = 200_000
	sessionSaltLen   = 16
)

// ErrSessionPassphrase means the session file is encrypted and the passphrase
// is missing or wrong.
var ErrSessionPassphrase = errors.New("gogram: session file is encrypted and the passphrase is missing or wrong")

func isEncryptedSession(b []byte) bool { return bytes.HasPrefix(b, sessionMagic) }

// sealSession encrypts plain session JSON under a passphrase.
func sealSession(plain []byte, pass string) ([]byte, error) {
	return sealSessionRounds(plain, pass, sessionKDFRounds)
}

func sealSessionRounds(plain []byte, pass string, rounds int) ([]byte, error) {
	hdr := make([]byte, 0, len(sessionMagic)+4+sessionSaltLen+12)
	hdr = append(hdr, sessionMagic...)
	hdr = binary.BigEndian.AppendUint32(hdr, uint32(rounds))
	rnd := make([]byte, sessionSaltLen+12)
	if _, err := rand.Read(rnd); err != nil {
		return nil, err
	}
	hdr = append(hdr, rnd...)
	gcm, err := sessionGCM(pass, rnd[:sessionSaltLen], rounds)
	if err != nil {
		return nil, err
	}
	return gcm.Seal(hdr, rnd[sessionSaltLen:], plain, hdr[:len(hdr)-12]), nil
}

func sessionGCM(pass string, salt []byte, rounds int) (cipher.AEAD, error) {
	key, err := pbkdf2.Key(sha256.New, pass, salt, rounds, 32)
	if err != nil {
		return nil, err
	}
	blk, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(blk)
}

// openSession decrypts a file made by sealSession.
func openSession(file []byte, pass string) ([]byte, error) {
	hl := len(sessionMagic) + 4 + sessionSaltLen + 12
	if !isEncryptedSession(file) || len(file) < hl+16 {
		return nil, errors.New("gogram: not an encrypted session file")
	}
	if pass == "" {
		return nil, ErrSessionPassphrase
	}
	rounds := int(binary.BigEndian.Uint32(file[len(sessionMagic):]))
	if rounds < 1 || rounds > 10_000_000 {
		return nil, errors.New("gogram: corrupt session header")
	}
	salt := file[len(sessionMagic)+4 : len(sessionMagic)+4+sessionSaltLen]
	nonce := file[hl-12 : hl]
	gcm, err := sessionGCM(pass, salt, rounds)
	if err != nil {
		return nil, err
	}
	plain, err := gcm.Open(nil, nonce, file[hl:], file[:hl-12])
	if err != nil {
		return nil, ErrSessionPassphrase
	}
	return plain, nil
}

// readSessionFile returns the plain JSON stored in path. A plain file is
// returned as it is, so enabling a passphrase later migrates the file on its
// next save. A missing file is not an error.
func readSessionFile(path, pass string) ([]byte, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	if isEncryptedSession(b) {
		return openSession(b, pass)
	}
	return b, nil
}

// writeSessionFile stores plain JSON, encrypted when pass is not empty. It
// writes a temporary file first and renames it, so a crash cannot leave a
// half written session behind.
func writeSessionFile(path, pass string, plain []byte) error {
	out := plain
	if pass != "" {
		var err error
		if out, err = sealSession(plain, pass); err != nil {
			return err
		}
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".session-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(out); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Chmod(name, 0o600); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		os.Remove(name)
		return err
	}
	return nil
}
