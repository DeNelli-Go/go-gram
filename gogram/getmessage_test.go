package gogram

import (
	"context"
	"testing"

	"github.com/DeNelli-Go/go-gram/tl"
)

func TestMediaInfo(t *testing.T) {
	doc := TL("message", "media", TL("messageMediaDocument", "document", TL("document",
		"mime_type", "application/pdf",
		"attributes", []any{TL("documentAttributeFilename", "file_name", "a.pdf")})))
	m := &Message{Raw: doc}
	if n, mt := m.MediaInfo(); n != "a.pdf" || mt != "application/pdf" {
		t.Fatalf("got %q %q", n, mt)
	}
	ph := &Message{Raw: TL("message", "media", TL("messageMediaPhoto"))}
	if _, mt := ph.MediaInfo(); mt != "image/jpeg" {
		t.Fatalf("photo mime %q", mt)
	}
	if n, mt := (&Message{}).MediaInfo(); n != "" || mt != "" {
		t.Fatal("empty message should give nothing")
	}
}

func TestUploadedFileMarshals(t *testing.T) {
	c := &Client{}
	save := func(_ context.Context, _ int64, _ int, _ []byte) error { return nil }
	f, err := c.upload(context.Background(), []byte("hello"), save)
	if err != nil {
		t.Fatal(err)
	}
	media := TL("inputMediaUploadedDocument", "file", f, "mime_type", "text/plain",
		"attributes", []any{})
	if _, err := tl.Marshal(media); err != nil {
		t.Fatalf("an uploaded file must serialise: %v", err)
	}
	if f.Str("md5_checksum") != "5d41402abc4b2a76b9719d911017c592" {
		t.Fatalf("md5 = %q", f.Str("md5_checksum"))
	}
}

func TestReplyTargetRequestMarshals(t *testing.T) {
	req := TL("channels.getMessages", "channel", TL("inputChannel", "channel_id", int64(1), "access_hash", int64(2)),
		"id", []any{TL("inputMessageReplyTo", "id", 5)})
	if _, err := tl.Marshal(req); err != nil {
		t.Fatalf("reply-target request must serialise: %v", err)
	}
}

func TestPhotoUploadHasExtension(t *testing.T) {
	c := &Client{}
	save := func(_ context.Context, _ int64, _ int, _ []byte) error { return nil }
	f, err := c.upload(context.Background(), []byte("jpegdata"), save)
	if err != nil {
		t.Fatal(err)
	}
	m := photoMedia(f)
	if got := m.Obj("file").Str("name"); got != "photo.jpg" {
		t.Fatalf("photo file name = %q, want one with a picture extension", got)
	}
	if _, err := tl.Marshal(m); err != nil {
		t.Fatal(err)
	}
}
