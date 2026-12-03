package gogram

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"
)

func TestKeyboardBuilders(t *testing.T) {
	kb := NewInlineKeyboard()
	kb.Row(CallbackButton("Yes", "v:y"), CallbackButton("No", "v:n"))
	kb.Row(URLButton("Site", "https://x.dev"))
	o := kb.Object()
	if o.Name != "replyInlineMarkup" {
		t.Fatalf("%s", o.Name)
	}
	rows := o.List("rows")
	if len(rows) != 2 {
		t.Fatalf("%v", rows)
	}
	row0 := rows[0].(*Object)
	btns := row0.List("buttons")
	if len(btns) != 2 || btns[0].(*Object).Name != "keyboardButtonCallback" {
		t.Fatalf("%v", btns)
	}
	if string(bytesOf(btns[0].(*Object).Get("data"))) != "v:y" {
		t.Fatal("data")
	}
	if btns[1].(*Object).Str("text") != "No" {
		t.Fatal("text")
	}
	url := rows[1].(*Object).List("buttons")[0].(*Object)
	if url.Name != "keyboardButtonUrl" || url.Str("url") != "https://x.dev" {
		t.Fatalf("%v", url)
	}
	// the markup must serialize through the real codec
	if _, err := Marshal(o); err != nil {
		t.Fatal(err)
	}
}

func TestReplyKeyboard(t *testing.T) {
	k := NewReplyKeyboard().Options(true, true, "pick")
	k.Row("a", "b").RowContact("share number")
	o := k.Object()
	if o.Name != "replyKeyboardMarkup" || !o.Bool("resize") || !o.Bool("single_use") || o.Str("placeholder") != "pick" {
		t.Fatalf("%v", o)
	}
	if len(o.List("rows")) != 2 {
		t.Fatal("rows")
	}
	if _, err := Marshal(o); err != nil {
		t.Fatal(err)
	}
}

func TestUploadChunking(t *testing.T) {
	c := &Client{}
	data := make([]byte, partSize*2+100)
	var ids []int64
	var sizes []int
	saver := func(_ context.Context, id int64, part int, b []byte) error {
		ids = append(ids, id)
		sizes = append(sizes, len(b))
		return nil
	}
	f, err := c.upload(context.Background(), data, saver)
	if err != nil {
		t.Fatal(err)
	}
	if f.Name != "inputFile" || f.Int("parts") != 3 {
		t.Fatalf("%v", f)
	}
	if sizes[0] != partSize || sizes[1] != partSize || sizes[2] != 100 {
		t.Fatalf("%v", sizes)
	}
	if ids[0] != ids[1] || ids[1] != ids[2] || ids[0] != f.Int("id") {
		t.Fatal("same file id for all parts")
	}
}

func TestUploadErrorStops(t *testing.T) {
	c := &Client{}
	saver := func(_ context.Context, id int64, part int, b []byte) error {
		if part == 1 {
			return errors.New("boom")
		}
		return nil
	}
	_, err := c.upload(context.Background(), make([]byte, partSize*3), saver)
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestFileLocationPhoto(t *testing.T) {
	m := TL("message", "id", 1, "media", TL("messageMediaPhoto",
		"photo", TL("photo", "id", int64(7), "access_hash", int64(9),
			"file_reference", []byte{1, 2},
			"sizes", []any{
				TL("photoSize", "type", "s", "size", 1000),
				TL("photoSizeProgressive", "type", "y", "size", 9000),
				TL("photoSize", "type", "m", "size", 3000),
			})))
	loc, size, err := fileLocation(m)
	if err != nil {
		t.Fatal(err)
	}
	if loc.Name != "inputPhotoFileLocation" || loc.Str("thumb_size") != "y" || size != 9000 {
		t.Fatalf("%v %d", loc, size)
	}
	if _, err := Marshal(TL("upload.getFile", "location", loc, "offset", 0, "limit", 100)); err != nil {
		t.Fatal(err)
	}
}

func TestFileLocationDocument(t *testing.T) {
	m := TL("message", "id", 1, "media", TL("messageMediaDocument",
		"document", TL("document", "id", int64(3), "access_hash", int64(4),
			"file_reference", []byte{5}, "size", 12345)))
	loc, size, err := fileLocation(m)
	if err != nil {
		t.Fatal(err)
	}
	if loc.Name != "inputDocumentFileLocation" || size != 12345 {
		t.Fatalf("%v %d", loc, size)
	}
	if _, _, err := fileLocation(TL("message", "id", 1)); err == nil {
		t.Fatal("no media should fail")
	}
}

func TestDownloadLoop(t *testing.T) {
	c := &Client{}
	full := bytes.Repeat([]byte("ab"), partSize) // 2 parts + a bit
	get := func(_ context.Context, loc *Object, off int64) ([]byte, error) {
		if int(off) >= len(full) {
			return nil, nil
		}
		end := int(off) + partSize
		if end > len(full) {
			end = len(full)
		}
		return full[off:end], nil
	}
	var buf bytes.Buffer
	if err := c.downloadTo(context.Background(), TL("inputDocumentFileLocation"), int64(len(full)), &buf, get); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(buf.Bytes(), full) {
		t.Fatalf("%d vs %d", buf.Len(), len(full))
	}
}

func TestReadSource(t *testing.T) {
	if b, _, err := readSource([]byte("x")); err != nil || string(b) != "x" {
		t.Fatal("bytes")
	}
	if b, _, err := readSource(bytes.NewReader([]byte("y"))); err != nil || string(b) != "y" {
		t.Fatal("reader")
	}
	if _, _, err := readSource(42); err == nil {
		t.Fatal("int should fail")
	}
	var _ io.Reader = bytes.NewReader(nil)
}
