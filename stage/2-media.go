package gogram

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// partSize is the upload/download chunk size. Telegram requires a multiple of
// 4 KiB that divides 1 MiB.
const partSize = 512 * 1024

// bigFileLimit switches from upload.saveFilePart to upload.saveBigFilePart.
const bigFileLimit = 10 * 1024 * 1024

// readSource accepts a file path, []byte, or io.Reader and returns the bytes.
func readSource(src any) ([]byte, string, error) {
	switch s := src.(type) {
	case string:
		b, err := os.ReadFile(s)
		if err != nil {
			return nil, "", err
		}
		return b, filepath.Base(s), nil
	case []byte:
		return s, "", nil
	case io.Reader:
		b, err := io.ReadAll(s)
		return b, "", err
	}
	return nil, "", fmt.Errorf("gogram: unsupported media source %T", src)
}

// upload saves data as a Telegram file and returns the inputFile TL object.
// savePart is replaceable in tests.
func (c *Client) upload(ctx context.Context, data []byte, savePart func(ctx context.Context, id int64, part int, b []byte) error) (*Object, error) {
	if len(data) == 0 {
		return nil, errors.New("gogram: empty file")
	}
	id := int64(binary.LittleEndian.Uint64(randBytes(8)))
	parts := (len(data) + partSize - 1) / partSize
	big := int64(len(data)) > bigFileLimit
	if savePart == nil {
		savePart = c.partSaver(big, parts)
	}
	for p := 0; p < parts; p++ {
		end := (p + 1) * partSize
		if end > len(data) {
			end = len(data)
		}
		if err := savePart(ctx, id, p, data[p*partSize:end]); err != nil {
			return nil, err
		}
	}
	if big {
		return TL("inputFileBig", "id", id, "parts", parts, "name", "file"), nil
	}
	// inputFile carries the md5 of the data; the TL layer needs the field
	// present even though Telegram does not verify it.
	sum := md5.Sum(data)
	return TL("inputFile", "id", id, "parts", parts, "name", "file", "md5_checksum", hex.EncodeToString(sum[:])), nil
}

// partSaver returns the function uploading one chunk with the right method.
func (c *Client) partSaver(big bool, totalParts int) func(ctx context.Context, id int64, part int, b []byte) error {
	return func(ctx context.Context, id int64, part int, b []byte) error {
		var req *Object
		if big {
			req = TL("upload.saveBigFilePart", "file_id", id, "file_part", part, "file_total_parts", totalParts, "bytes", b)
		} else {
			req = TL("upload.saveFilePart", "file_id", id, "file_part", part, "bytes", b)
		}
		v, err := c.Invoke(ctx, req)
		if err != nil {
			return err
		}
		if ok, _ := v.(bool); !ok {
			return errors.New("gogram: saveFilePart did not confirm")
		}
		return nil
	}
}

// DocumentOption adjusts SendDocument, SendVideo, SendAudio and SendVoice.
type DocumentOption func(*docOpts)

type docOpts struct {
	fileName  string
	mime      string
	width     int
	height    int
	duration  int
	round     bool
	supports  bool
	performer string
	title     string
	waveform  []byte
	thumb     any
}

// FileName sets the displayed file name.
func FileName(n string) DocumentOption { return func(o *docOpts) { o.fileName = n } }

// MimeType overrides the detected MIME type.
func MimeType(m string) DocumentOption { return func(o *docOpts) { o.mime = m } }

// Dimensions sets the video size; Duration the play time in seconds.
func Dimensions(w, h, seconds int) DocumentOption {
	return func(o *docOpts) { o.width, o.height, o.duration = w, h, seconds }
}

// Streaming allows the video to be played while downloading.
func Streaming() DocumentOption { return func(o *docOpts) { o.supports = true } }

// AudioMeta sets performer and title shown in the player.
func AudioMeta(performer, title string) DocumentOption {
	return func(o *docOpts) { o.performer, o.title = performer, title }
}

var mimeByExt = map[string]string{
	".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".png": "image/png", ".gif": "image/gif",
	".webp": "image/webp", ".mp4": "video/mp4", ".webm": "video/webm", ".mkv": "video/x-matroska",
	".mp3": "audio/mpeg", ".m4a": "audio/mp4", ".ogg": "audio/ogg", ".opus": "audio/ogg",
	".flac": "audio/flac", ".wav": "audio/wav", ".pdf": "application/pdf", ".zip": "application/zip",
	".txt": "text/plain", ".json": "application/json",
}

func mimeFor(name, override string) string {
	if override != "" {
		return override
	}
	if m, ok := mimeByExt[strings.ToLower(filepath.Ext(name))]; ok {
		return m
	}
	return "application/octet-stream"
}

func (c *Client) sendMedia(ctx context.Context, peer any, media *Object, caption string, opts []SendOption) (*Message, error) {
	ip, err := c.inputPeer(ctx, peer)
	if err != nil {
		return nil, err
	}
	rid := int64(binary.LittleEndian.Uint64(randBytes(8)))
	req := TL("messages.sendMedia", "peer", ip, "media", media, "random_id", rid)
	if err := c.applySendOpts(req, peer, caption, opts); err != nil {
		return nil, err
	}
	return c.firstMessage(c.Invoke(ctx, req))
}

// SendPhoto uploads and sends a picture. src is a file path, []byte or io.Reader.
// The caption follows Config.ParseMode or the Parse option.
func (c *Client) SendPhoto(ctx context.Context, peer any, src any, caption string, opts ...SendOption) (*Message, error) {
	data, _, err := readSource(src)
	if err != nil {
		return nil, err
	}
	f, err := c.upload(ctx, data, nil)
	if err != nil {
		return nil, err
	}
	return c.sendMedia(ctx, peer, photoMedia(f), caption, opts)
}

// photoMedia wraps an uploaded file as a photo. Telegram rejects a photo whose
// file name has no picture extension (PHOTO_EXT_INVALID).
func photoMedia(f *Object) *Object {
	f.Fields["name"] = "photo.jpg"
	return TL("inputMediaUploadedPhoto", "file", f)
}

// SendDocument uploads and sends any file. See DocumentOption for metadata.
func (c *Client) SendDocument(ctx context.Context, peer any, src any, caption string, dopts []DocumentOption, opts ...SendOption) (*Message, error) {
	return c.sendDocument(ctx, peer, src, caption, "", dopts, opts)
}

// SendVideo sends a video file (use Dimensions and Streaming for best results).
func (c *Client) SendVideo(ctx context.Context, peer any, src any, caption string, dopts []DocumentOption, opts ...SendOption) (*Message, error) {
	return c.sendDocument(ctx, peer, src, caption, "video", dopts, opts)
}

// SendAudio sends a music track (AudioMeta sets performer and title).
func (c *Client) SendAudio(ctx context.Context, peer any, src any, caption string, dopts []DocumentOption, opts ...SendOption) (*Message, error) {
	return c.sendDocument(ctx, peer, src, caption, "audio", dopts, opts)
}

// SendVoice sends a voice note.
func (c *Client) SendVoice(ctx context.Context, peer any, src any, dopts []DocumentOption, opts ...SendOption) (*Message, error) {
	return c.sendDocument(ctx, peer, src, "", "voice", dopts, opts)
}

func (c *Client) sendDocument(ctx context.Context, peer any, src any, caption, kind string, dopts []DocumentOption, opts []SendOption) (*Message, error) {
	data, name, err := readSource(src)
	if err != nil {
		return nil, err
	}
	d := docOpts{fileName: name}
	for _, o := range dopts {
		o(&d)
	}
	if d.fileName == "" {
		d.fileName = "file"
	}
	f, err := c.upload(ctx, data, nil)
	if err != nil {
		return nil, err
	}
	f.Fields["name"] = d.fileName
	attrs := []any{TL("documentAttributeFilename", "file_name", d.fileName)}
	switch kind {
	case "video":
		a := TL("documentAttributeVideo", "w", d.width, "h", d.height, "duration", d.duration)
		if d.round {
			a.Fields["round_message"] = true
		}
		if d.supports {
			a.Fields["supports_streaming"] = true
		}
		attrs = append(attrs, a)
	case "audio", "voice":
		a := TL("documentAttributeAudio", "duration", d.duration)
		if kind == "voice" {
			a.Fields["voice"] = true
			if len(d.waveform) > 0 {
				a.Fields["waveform"] = d.waveform
			}
		} else {
			if d.performer != "" {
				a.Fields["performer"] = d.performer
			}
			if d.title != "" {
				a.Fields["title"] = d.title
			}
		}
		attrs = append(attrs, a)
	}
	media := TL("inputMediaUploadedDocument", "file", f,
		"mime_type", mimeFor(d.fileName, d.mime), "attributes", attrs)
	return c.sendMedia(ctx, peer, media, caption, opts)
}

// ---- download ----

// fileLocation extracts the download location and size from a message's media.
func fileLocation(m *Object) (loc *Object, size int64, err error) {
	md := m.Obj("media")
	if md == nil {
		return nil, 0, errors.New("gogram: message has no media")
	}
	switch md.Name {
	case "messageMediaPhoto":
		p := md.Obj("photo")
		if p == nil {
			return nil, 0, errors.New("gogram: empty photo")
		}
		best, bsize := "", int64(0)
		for _, s := range p.List("sizes") {
			if so, ok := s.(*Object); ok && (so.Name == "photoSize" || so.Name == "photoSizeProgressive") {
				if so.Int("size") >= bsize {
					best, bsize = so.Str("type"), so.Int("size")
				}
			}
		}
		if best == "" {
			return nil, 0, errors.New("gogram: no usable photo size")
		}
		return TL("inputPhotoFileLocation", "id", p.Int("id"), "access_hash", p.Int("access_hash"),
			"file_reference", bytesOf(p.Get("file_reference")), "thumb_size", best), bsize, nil
	case "messageMediaDocument":
		d := md.Obj("document")
		if d == nil {
			return nil, 0, errors.New("gogram: empty document")
		}
		return TL("inputDocumentFileLocation", "id", d.Int("id"), "access_hash", d.Int("access_hash"),
			"file_reference", bytesOf(d.Get("file_reference")), "thumb_size", ""), d.Int("size"), nil
	}
	return nil, 0, fmt.Errorf("gogram: cannot download media type %s", md.Name)
}

// downloadTo streams a file location to w in chunks. getFile is a test hook.
func (c *Client) downloadTo(ctx context.Context, loc *Object, size int64, w io.Writer, getFile func(ctx context.Context, loc *Object, offset int64) ([]byte, error)) error {
	if getFile == nil {
		getFile = c.getFileChunk
	}
	var off int64
	for {
		b, err := getFile(ctx, loc, off)
		if err != nil {
			var redir *errCdnRedirect
			if errors.As(err, &redir) {
				return c.downloadCdn(ctx, redir.r, off, size, w)
			}
			return err
		}
		if len(b) == 0 {
			break
		}
		if _, err := w.Write(b); err != nil {
			return err
		}
		off += int64(len(b))
		if len(b) < partSize || (size > 0 && off >= size) {
			break
		}
	}
	return nil
}

func (c *Client) getFileChunk(ctx context.Context, loc *Object, offset int64) ([]byte, error) {
	v, err := c.Invoke(ctx, TL("upload.getFile", "location", loc, "offset", offset, "limit", partSize))
	if err != nil {
		return nil, err
	}
	o, ok := v.(*Object)
	if !ok {
		return nil, fmt.Errorf("gogram: unexpected getFile answer %v", v)
	}
	if r := parseCdnRedirect(o); r != nil {
		return nil, &errCdnRedirect{r}
	}
	if o.Name != "upload.file" {
		return nil, fmt.Errorf("gogram: unexpected getFile answer %v", v)
	}
	return bytesOf(o.Get("bytes")), nil
}

// Download fetches the message's media. It returns the file bytes.
func (m *Message) Download(ctx context.Context) ([]byte, error) {
	if m.Raw == nil {
		return nil, errors.New("gogram: no raw message to download from")
	}
	loc, size, err := fileLocation(m.Raw)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := m.client.downloadTo(ctx, loc, size, &buf, nil); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// DownloadTo writes the message's media to w (for example an open file).
func (m *Message) DownloadTo(ctx context.Context, w io.Writer) error {
	if m.Raw == nil {
		return errors.New("gogram: no raw message to download from")
	}
	loc, size, err := fileLocation(m.Raw)
	if err != nil {
		return err
	}
	return m.client.downloadTo(ctx, loc, size, w, nil)
}
