package gogram

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
)

func TestFileMigrateDC(t *testing.T) {
	if n := fileMigrateDC(&RPCError{Code: 303, Message: "FILE_MIGRATE_4"}); n != 4 {
		t.Fatalf("got %d", n)
	}
	for _, m := range []string{"PHONE_MIGRATE_2", "FLOOD_WAIT_3", "FILE_REFERENCE_EXPIRED"} {
		if n := fileMigrateDC(&RPCError{Code: 303, Message: m}); n != 0 {
			t.Fatalf("%s: got %d", m, n)
		}
	}
}

func TestSessionDataMediaAuthRoundTrip(t *testing.T) {
	key := base64.StdEncoding.EncodeToString(make([]byte, 256))
	in := sessionData{DC: 2, AuthKey: key, Salt: 42, UserID: 7, IsBot: true,
		Media: map[int]dcAuth{4: {Key: key, Salt: 99}}}
	b, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var out sessionData
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	if out.Media[4].Key != key || out.Media[4].Salt != 99 {
		t.Fatalf("media auth lost: %+v", out.Media)
	}
	// old session files without media auth still load
	var legacy sessionData
	if err := json.Unmarshal([]byte(`{"dc":2,"auth_key":"`+key+`","salt":5,"user_id":1,"is_bot":false}`), &legacy); err != nil {
		t.Fatal(err)
	}
	if len(legacy.Media) != 0 {
		t.Fatal("legacy file gained media auth")
	}
}

func TestInvokeDCUnknownCenter(t *testing.T) {
	// An unknown data center id fails before any network use.
	c := NewClient(Config{})
	_, err := c.InvokeDC(context.Background(), 99, TL("upload.getFile", "location",
		TL("inputDocumentFileLocation", "id", 1, "access_hash", 2, "file_reference", []byte{1}, "thumb_size", ""),
		"offset", 0, "limit", 1))
	if err == nil || !strings.Contains(err.Error(), "unknown data center") {
		t.Fatalf("want unknown-DC error, got %v", err)
	}
}
