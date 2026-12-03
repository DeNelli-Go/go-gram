package gogram

import (
	"github.com/shamilhabeebnelli/go-gram/internal/mtproto"
	"github.com/shamilhabeebnelli/go-gram/tl"

	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
)

// ---- CDN downloads ----
//
// Popular files are served from Telegram's CDN cache: upload.getFile answers
// upload.fileCdnRedirect and the chunks come from a CDN data center over an
// unauthorized MTProto connection (upload.getCdnFile), AES-256-CTR encrypted.
// Every chunk is checked against the SHA-256 hashes Telegram signs; chunks the
// CDN lost are refetched from the main DC with upload.reuploadCdnFile.

type cdnHash struct {
	offset int64
	limit  int64
	hash   []byte
}

type cdnRedirect struct {
	dcID   int
	token  []byte
	key    []byte
	iv     []byte
	hashes []cdnHash
}

// errCdnRedirect carries a redirect out of getFileChunk up to downloadTo.
type errCdnRedirect struct{ r *cdnRedirect }

func (e *errCdnRedirect) Error() string { return "gogram: file moved to CDN" }

func parseCdnRedirect(o *Object) *cdnRedirect {
	if o == nil || o.Name != "upload.fileCdnRedirect" {
		return nil
	}
	r := &cdnRedirect{
		dcID:  int(o.Int("dc_id")),
		token: bytesOf(o.Get("file_token")),
		key:   bytesOf(o.Get("encryption_key")),
		iv:    bytesOf(o.Get("encryption_iv")),
	}
	for _, h := range o.List("file_hashes") {
		if ho, ok := h.(*Object); ok && ho.Name == "fileHash" {
			r.hashes = append(r.hashes, cdnHash{offset: ho.Int("offset"), limit: ho.Int("limit"), hash: bytesOf(ho.Get("hash"))})
		}
	}
	return r
}

// cdnDCAddr finds a CDN data center's address in a help.getConfig answer.
func cdnDCAddr(conf *Object, dc int) (string, error) {
	if conf == nil || conf.Name != "config" {
		return "", fmt.Errorf("gogram: unexpected config answer %v", conf)
	}
	for _, d := range conf.List("dc_options") {
		if o, ok := d.(*Object); ok && o.Name == "dcOption" && o.Bool("cdn") && int(o.Int("id")) == dc && !o.Bool("ipv6") {
			return fmt.Sprintf("%s:%d", o.Str("ip_address"), o.Int("port")), nil
		}
	}
	return "", fmt.Errorf("gogram: no CDN address for data center %d", dc)
}

// cdnDecrypt AES-256-CTR decrypts one chunk starting at absolute file offset
// (offsets are always 16-byte aligned in this client).
func cdnDecrypt(key, iv []byte, offset int64, data []byte) ([]byte, error) {
	if len(key) != 32 || len(iv) != 16 {
		return nil, errors.New("gogram: bad CDN key or iv length")
	}
	if offset%16 != 0 {
		return nil, errors.New("gogram: CDN offset not 16-byte aligned")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	ctr := make([]byte, 16)
	copy(ctr, iv)
	// advance the counter by offset/16 blocks, big-endian
	n := new(uint64)
	hi := binary.BigEndian.Uint64(ctr[:8])
	lo := binary.BigEndian.Uint64(ctr[8:])
	*n = uint64(offset / 16)
	lo += *n
	if lo < *n {
		hi++
	}
	binary.BigEndian.PutUint64(ctr[:8], hi)
	binary.BigEndian.PutUint64(ctr[8:], lo)
	out := make([]byte, len(data))
	cipher.NewCTR(block, ctr).XORKeyStream(out, data)
	return out, nil
}

// hashFor returns the signed hash covering [offset, offset+n), if known.
func hashFor(hashes []cdnHash, offset, n int64) ([]byte, bool) {
	for _, h := range hashes {
		if h.offset == offset && h.limit == n {
			return h.hash, true
		}
	}
	return nil, false
}

// verifyChunk checks a decrypted chunk against its signed hash.
func verifyChunk(hashes []cdnHash, offset int64, data []byte) error {
	h, ok := hashFor(hashes, offset, int64(len(data)))
	if !ok {
		return fmt.Errorf("gogram: no CDN hash for chunk at %d (%d bytes)", offset, len(data))
	}
	sum := sha256.Sum256(data)
	if string(sum[:]) != string(h) {
		return fmt.Errorf("gogram: CDN chunk at %d failed hash verification", offset)
	}
	return nil
}

// cdnHooks are the three wire calls the CDN loop needs, injectable for tests.
type cdnHooks struct {
	// getFile returns raw (still encrypted) chunk bytes, or reuploadToken when
	// the CDN asks for a reupload.
	getFile   func(ctx context.Context, offset, limit int64) (raw, reuploadToken []byte, err error)
	getHashes func(ctx context.Context, offset int64) ([]cdnHash, error)
	reupload  func(ctx context.Context, requestToken []byte) ([]cdnHash, error)
}

// fetchCdnChunk gets, decrypts and verifies one chunk, reuploading as needed.
func fetchCdnChunk(ctx context.Context, h *cdnHooks, r *cdnRedirect, hashes []cdnHash, offset, limit int64) ([]byte, []cdnHash, error) {
	for reuploads := 0; ; reuploads++ {
		raw, rt, err := h.getFile(ctx, offset, limit)
		if err != nil {
			return nil, hashes, err
		}
		if rt != nil {
			if reuploads >= 3 {
				return nil, hashes, errors.New("gogram: CDN keeps asking for reupload")
			}
			fresh, err := h.reupload(ctx, rt)
			if err != nil {
				return nil, hashes, err
			}
			hashes = mergeHashes(hashes, fresh)
			continue
		}
		if len(raw) == 0 {
			return nil, hashes, nil // end of file
		}
		plain, err := cdnDecrypt(r.key, r.iv, offset, raw)
		if err != nil {
			return nil, hashes, err
		}
		if err := verifyChunk(hashes, offset, plain); err != nil {
			// hashes for this range may not have arrived yet
			fresh, ferr := h.getHashes(ctx, offset)
			if ferr != nil {
				return nil, hashes, err
			}
			hashes = mergeHashes(hashes, fresh)
			if verr := verifyChunk(hashes, offset, plain); verr != nil {
				return nil, hashes, verr
			}
		}
		return plain, hashes, nil
	}
}

func mergeHashes(dst, src []cdnHash) []cdnHash {
	for _, h := range src {
		found := false
		for _, d := range dst {
			if d.offset == h.offset && d.limit == h.limit {
				found = true
				break
			}
		}
		if !found {
			dst = append(dst, h)
		}
	}
	return dst
}

// downloadCdn streams a redirected file from the CDN, starting at offset.
func (c *Client) downloadCdn(ctx context.Context, r *cdnRedirect, offset, size int64, w interface{ Write([]byte) (int, error) }) error {
	conf, err := c.Invoke(ctx, TL("help.getConfig"))
	if err != nil {
		return err
	}
	co, ok := conf.(*Object)
	if !ok {
		return fmt.Errorf("gogram: unexpected config answer %v", conf)
	}
	addr, err := cdnDCAddr(co, r.dcID)
	if err != nil {
		return err
	}
	tr, err := mtproto.DialTransport(ctx, addr, c.cfg.Proxy)
	if err != nil {
		return err
	}
	ids := mtproto.NewMsgIDs()
	res, err := mtproto.GenerateAuthKey(ctx, tr, ids, r.dcID)
	if err != nil {
		tr.Close()
		return err
	}
	sess := mtproto.NewSession(tr, ids, res.Key, res.Salt)
	defer sess.Close()
	call := func(ctx context.Context, req *Object) (any, error) {
		typ, ok := tl.MethodType(req.Name)
		if !ok {
			return nil, fmt.Errorf("gogram: %q is not an API method", req.Name)
		}
		body, err := tl.Marshal(req)
		if err != nil {
			return nil, err
		}
		return sess.Call(ctx, body, typ)
	}
	hooks := &cdnHooks{
		getFile: func(ctx context.Context, off, limit int64) ([]byte, []byte, error) {
			v, err := call(ctx, TL("upload.getCdnFile", "file_token", r.token, "offset", off, "limit", int(limit)))
			if err != nil {
				return nil, nil, err
			}
			o, ok := v.(*Object)
			if !ok {
				return nil, nil, fmt.Errorf("gogram: unexpected getCdnFile answer %v", v)
			}
			switch o.Name {
			case "upload.cdnFile":
				return bytesOf(o.Get("bytes")), nil, nil
			case "upload.cdnFileReuploadNeeded":
				return nil, bytesOf(o.Get("request_token")), nil
			}
			return nil, nil, fmt.Errorf("gogram: unexpected getCdnFile answer %s", o.Name)
		},
		getHashes: func(ctx context.Context, off int64) ([]cdnHash, error) {
			v, err := call(ctx, TL("upload.getCdnFileHashes", "file_token", r.token, "offset", off))
			if err != nil {
				return nil, err
			}
			return hashList(v)
		},
		reupload: func(ctx context.Context, rt []byte) ([]cdnHash, error) {
			v, err := c.Invoke(ctx, TL("upload.reuploadCdnFile", "file_token", r.token, "request_token", rt))
			if err != nil {
				return nil, err
			}
			return hashList(v)
		},
	}
	hashes := r.hashes
	off := offset
	for {
		plain, h2, err := fetchCdnChunk(ctx, hooks, r, hashes, off, partSize)
		if err != nil {
			return err
		}
		hashes = h2
		if len(plain) == 0 {
			return nil
		}
		if _, err := w.Write(plain); err != nil {
			return err
		}
		off += int64(len(plain))
		if len(plain) < partSize || (size > 0 && off >= size) {
			return nil
		}
	}
}

// hashList decodes a Vector<FileHash> method answer.
func hashList(v any) ([]cdnHash, error) {
	l, ok := v.([]any)
	if !ok {
		return nil, fmt.Errorf("gogram: unexpected hash answer %v", v)
	}
	var out []cdnHash
	for _, e := range l {
		o, ok := e.(*Object)
		if !ok || o.Name != "fileHash" {
			return nil, fmt.Errorf("gogram: unexpected hash entry %v", e)
		}
		out = append(out, cdnHash{offset: o.Int("offset"), limit: o.Int("limit"), hash: bytesOf(o.Get("hash"))})
	}
	return out, nil
}
