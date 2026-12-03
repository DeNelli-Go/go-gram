package gogram

import (
	"bytes"
	"crypto/pbkdf2"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestPBKDF2Vector(t *testing.T) {
	// RFC 7914 section 11 test vector for PBKDF2-HMAC-SHA-256, 1 round... use RFC 6070 style
	// vector for SHA-256 (password/salt, 2 rounds, 32 bytes).
	k, err := pbkdf2.Key(sha256.New, "password", []byte("salt"), 2, 32)
	if err != nil {
		t.Fatal(err)
	}
	if got := hex.EncodeToString(k); got != "ae4d0c95af6b46d32d0adff928f06dd02a303f8ef3c251dfd6e2d85a95474c43" {
		t.Fatalf("kdf %s", got)
	}
}

func TestSessionSealOpen(t *testing.T) {
	plain := []byte(`{"dc":2,"auth_key":"abc"}`)
	enc, err := sealSessionRounds(plain, "correct horse", 1000)
	if err != nil {
		t.Fatal(err)
	}
	if !isEncryptedSession(enc) || bytes.Contains(enc, []byte("auth_key")) {
		t.Fatal("output is not encrypted")
	}
	got, err := openSession(enc, "correct horse")
	if err != nil || !bytes.Equal(got, plain) {
		t.Fatalf("round trip: %v", err)
	}
	if _, err := openSession(enc, "wrong"); !errors.Is(err, ErrSessionPassphrase) {
		t.Fatalf("wrong passphrase: %v", err)
	}
	if _, err := openSession(enc, ""); !errors.Is(err, ErrSessionPassphrase) {
		t.Fatalf("no passphrase: %v", err)
	}
	for _, i := range []int{3, len(sessionMagic) + 1, len(sessionMagic) + 6, len(enc) - 1} {
		c := append([]byte(nil), enc...)
		c[i] ^= 1
		if _, err := openSession(c, "correct horse"); err == nil {
			t.Fatalf("tampered byte %d accepted", i)
		}
	}
	enc2, _ := sealSessionRounds(plain, "correct horse", 1000)
	if bytes.Equal(enc, enc2) {
		t.Fatal("salt and nonce are not random")
	}
}

func TestSessionFilePlainAndEncrypted(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "s.session")
	if b, err := readSessionFile(path, ""); b != nil || err != nil {
		t.Fatalf("missing file: %v %v", b, err)
	}
	if err := writeSessionFile(path, "", []byte(`{"dc":4}`)); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	if string(raw) != `{"dc":4}` {
		t.Fatalf("plain file changed: %s", raw)
	}
	// A passphrase on a plain file still reads it (migration on next save).
	if b, err := readSessionFile(path, "pw"); err != nil || string(b) != `{"dc":4}` {
		t.Fatalf("%s %v", b, err)
	}
	if err := writeSessionFile(path, "pw", []byte(`{"dc":5}`)); err != nil {
		t.Fatal(err)
	}
	raw, _ = os.ReadFile(path)
	if !isEncryptedSession(raw) {
		t.Fatal("file not encrypted")
	}
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", st.Mode())
	}
	if b, err := readSessionFile(path, "pw"); err != nil || string(b) != `{"dc":5}` {
		t.Fatalf("%s %v", b, err)
	}
	if _, err := readSessionFile(path, "nope"); !errors.Is(err, ErrSessionPassphrase) {
		t.Fatalf("got %v", err)
	}
	if _, err := readSessionFile(path, ""); !errors.Is(err, ErrSessionPassphrase) {
		t.Fatalf("got %v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".session-*")); len(left) != 0 {
		t.Fatalf("temp files left: %v", left)
	}
}

func TestClientSavesEncrypted(t *testing.T) {
	path := filepath.Join(t.TempDir(), "c.session")
	c := NewClient(Config{SessionFile: path, SessionPassphrase: "pw"})
	c.data = sessionData{DC: 2, AuthKey: "QUJD", Salt: 1}
	c.saveSession()
	raw, err := os.ReadFile(path)
	if err != nil || !isEncryptedSession(raw) || bytes.Contains(raw, []byte("QUJD")) {
		t.Fatalf("not encrypted: %v", err)
	}
	b, err := readSessionFile(path, "pw")
	if err != nil || !bytes.Contains(b, []byte("QUJD")) {
		t.Fatalf("%s %v", b, err)
	}
	c2 := NewClient(Config{SessionFile: path})
	if err := c2.Connect(t.Context()); !errors.Is(err, ErrSessionPassphrase) {
		t.Fatalf("connect without passphrase: %v", err)
	}
}
