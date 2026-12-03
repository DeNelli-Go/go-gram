package gogram

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"testing"
)

func testRedirect(t *testing.T, plain []byte, chunk int64) (*cdnRedirect, []byte, []cdnHash) {
	t.Helper()
	r := &cdnRedirect{dcID: 203, token: []byte("tok"), key: make([]byte, 32), iv: make([]byte, 16)}
	rand.Read(r.key)
	rand.Read(r.iv)
	block, err := aes.NewCipher(r.key)
	if err != nil {
		t.Fatal(err)
	}
	enc := make([]byte, len(plain))
	cipher.NewCTR(block, r.iv).XORKeyStream(enc, plain)
	var hashes []cdnHash
	for off := int64(0); off < int64(len(plain)); off += chunk {
		n := chunk
		if off+n > int64(len(plain)) {
			n = int64(len(plain)) - off
		}
		sum := sha256.Sum256(plain[off : off+n])
		hashes = append(hashes, cdnHash{offset: off, limit: n, hash: sum[:]})
	}
	return r, enc, hashes
}

func TestParseCdnRedirect(t *testing.T) {
	o := TL("upload.fileCdnRedirect", "dc_id", 203, "file_token", []byte{1, 2},
		"encryption_key", make([]byte, 32), "encryption_iv", make([]byte, 16),
		"file_hashes", []any{TL("fileHash", "offset", int64(0), "limit", 4096, "hash", make([]byte, 32))})
	r := parseCdnRedirect(o)
	if r == nil || r.dcID != 203 || len(r.hashes) != 1 || r.hashes[0].limit != 4096 {
		t.Fatalf("bad redirect %+v", r)
	}
	if parseCdnRedirect(TL("upload.file", "bytes", []byte{})) != nil {
		t.Fatal("non-redirect parsed")
	}
}

func TestCdnDCAddr(t *testing.T) {
	conf := TL("config", "dc_options", []any{
		TL("dcOption", "id", 2, "ip_address", "149.154.167.51", "port", 443),
		TL("dcOption", "cdn", true, "id", 203, "ip_address", "91.108.56.200", "port", 443),
	})
	a, err := cdnDCAddr(conf, 203)
	if err != nil || a != "91.108.56.200:443" {
		t.Fatalf("addr %q err %v", a, err)
	}
	if _, err := cdnDCAddr(conf, 2); err == nil {
		t.Fatal("dc 2 is not a CDN center")
	}
	if _, err := cdnDCAddr(TL("help.config", "x", 1), 203); err == nil {
		t.Fatal("non-config accepted")
	}
}

func TestCdnDecryptOffsets(t *testing.T) {
	plain := make([]byte, 3*4096+123)
	rand.Read(plain)
	r, enc, _ := testRedirect(t, plain, 4096)
	var back bytes.Buffer
	for off := int64(0); off < int64(len(plain)); off += 4096 {
		n := int64(4096)
		if off+n > int64(len(plain)) {
			n = int64(len(plain)) - off
		}
		d, err := cdnDecrypt(r.key, r.iv, off, enc[off:off+n])
		if err != nil {
			t.Fatal(err)
		}
		back.Write(d)
	}
	if !bytes.Equal(back.Bytes(), plain) {
		t.Fatal("chunked CDN decryption does not reassemble the file")
	}
	if _, err := cdnDecrypt(r.key, r.iv, 8, enc[:32]); err == nil {
		t.Fatal("unaligned offset accepted")
	}
}

func cdnHooksFor(enc, hashesSrc []byte, chunk int64, hashes []cdnHash) *cdnHooks {
	reuploads := 0
	return &cdnHooks{
		getFile: func(_ context.Context, off, limit int64) ([]byte, []byte, error) {
			if off >= int64(len(enc)) {
				return nil, nil, nil
			}
			n := limit
			if off+n > int64(len(enc)) {
				n = int64(len(enc)) - off
			}
			b := make([]byte, n)
			copy(b, enc[off:off+n])
			return b, nil, nil
		},
		getHashes: func(_ context.Context, off int64) ([]cdnHash, error) {
			return hashes, nil
		},
		reupload: func(_ context.Context, rt []byte) ([]cdnHash, error) {
			reuploads++
			return hashes, nil
		},
	}
}

func TestFetchCdnChunkHappy(t *testing.T) {
	plain := make([]byte, 8192)
	rand.Read(plain)
	r, enc, hashes := testRedirect(t, plain, 4096)
	h := cdnHooksFor(enc, nil, 4096, hashes)
	got, _, err := fetchCdnChunk(context.Background(), h, r, hashes, 0, 4096)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, plain[:4096]) {
		t.Fatal("chunk mismatch")
	}
}

func TestFetchCdnChunkReupload(t *testing.T) {
	plain := make([]byte, 4096)
	rand.Read(plain)
	r, enc, hashes := testRedirect(t, plain, 4096)
	calls := 0
	h := &cdnHooks{
		getFile: func(_ context.Context, off, limit int64) ([]byte, []byte, error) {
			calls++
			if calls == 1 {
				return nil, []byte("req-tok"), nil
			}
			b := make([]byte, limit)
			copy(b, enc[off:off+limit])
			return b, nil, nil
		},
		getHashes: func(_ context.Context, off int64) ([]cdnHash, error) { return nil, errors.New("unused") },
		reupload: func(_ context.Context, rt []byte) ([]cdnHash, error) {
			if string(rt) != "req-tok" {
				t.Fatalf("reupload token %q", rt)
			}
			return hashes, nil
		},
	}
	got, h2, err := fetchCdnChunk(context.Background(), h, r, nil, 0, 4096)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, plain) || calls != 2 || len(h2) == 0 {
		t.Fatalf("reupload path broken: calls=%d hashes=%d", calls, len(h2))
	}
}

func TestFetchCdnChunkBadHash(t *testing.T) {
	plain := make([]byte, 4096)
	rand.Read(plain)
	r, enc, _ := testRedirect(t, plain, 4096)
	bad := []cdnHash{{offset: 0, limit: 4096, hash: make([]byte, 32)}}
	h := &cdnHooks{
		getFile: func(_ context.Context, off, limit int64) ([]byte, []byte, error) {
			b := make([]byte, limit)
			copy(b, enc[off:off+limit])
			return b, nil, nil
		},
		getHashes: func(_ context.Context, off int64) ([]cdnHash, error) { return bad, nil },
		reupload:  func(_ context.Context, rt []byte) ([]cdnHash, error) { return nil, nil },
	}
	if _, _, err := fetchCdnChunk(context.Background(), h, r, bad, 0, 4096); err == nil {
		t.Fatal("corrupt chunk accepted")
	}
}

func TestFetchCdnChunkReuploadLoop(t *testing.T) {
	r := &cdnRedirect{key: make([]byte, 32), iv: make([]byte, 16)}
	h := &cdnHooks{
		getFile:   func(_ context.Context, off, limit int64) ([]byte, []byte, error) { return nil, []byte("t"), nil },
		getHashes: func(_ context.Context, off int64) ([]cdnHash, error) { return nil, nil },
		reupload:  func(_ context.Context, rt []byte) ([]cdnHash, error) { return nil, nil },
	}
	if _, _, err := fetchCdnChunk(context.Background(), h, r, nil, 0, 4096); err == nil {
		t.Fatal("endless reupload accepted")
	}
}

func TestMergeHashes(t *testing.T) {
	a := []cdnHash{{offset: 0, limit: 10, hash: []byte{1}}}
	b := []cdnHash{{offset: 0, limit: 10, hash: []byte{2}}, {offset: 10, limit: 10, hash: []byte{3}}}
	out := mergeHashes(a, b)
	if len(out) != 2 || out[0].hash[0] != 1 {
		t.Fatalf("merge %+v", out)
	}
}
