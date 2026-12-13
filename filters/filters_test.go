package filters

import (
	"testing"
	"time"

	gogram "denelli.in/gogram/gogram"
)

func msg(text string) *gogram.Message {
	return &gogram.Message{Text: text, ChatID: 5, FromID: 7, ChatType: "private"}
}

func TestTextFilters(t *testing.T) {
	cases := []struct {
		name string
		f    Filter
		text string
		want bool
	}{
		{"all", All, "", true},
		{"text", Text, "hello", true},
		{"text empty", Text, "", false},
		{"command", Command, "/start", true},
		{"command plain", Command, "start", false},
		{"prefix", HasPrefix("/start"), "/start now", true},
		{"prefix miss", HasPrefix("/start"), "go /start", false},
		{"suffix", HasSuffix("now"), "start now", true},
		{"suffix miss", HasSuffix("now"), "now start", false},
		{"contains", Contains("ell"), "hello", true},
		{"contains miss", Contains("zzz"), "hello", false},
		{"equal", Equal("hello"), "hello", true},
		{"equal miss", Equal("hello"), "hello!", false},
		{"regex", Regex(`^h.*o$`), "hello", true},
		{"regex miss", Regex(`^h.*o$`), "help", false},
	}
	for _, tc := range cases {
		if got := tc.f(msg(tc.text)); got != tc.want {
			t.Fatalf("%s: got %v want %v", tc.name, got, tc.want)
		}
	}
}

func TestChatAndSenderFilters(t *testing.T) {
	m := &gogram.Message{Text: "hi", ChatID: -5518068963, FromID: 42, ChatType: "group"}
	if !FromUserID(42)(m) || FromUserID(43)(m) {
		t.Fatal("FromUserID")
	}
	if !ChatID(-5518068963)(m) || ChatID(5)(m) {
		t.Fatal("ChatID")
	}
	if !ChatType("group")(m) || ChatType("private")(m) {
		t.Fatal("ChatType")
	}
	if !Group(m) || Private(m) || Supergroup(m) || Channel(m) {
		t.Fatal("chat kind helpers")
	}
	post := &gogram.Message{ChatID: -1001234, Post: true, ChatType: "channel"}
	if !Channel(post) || !ChatType("channel")(post) {
		t.Fatal("channel post")
	}
}

func TestMediaAndServiceFilters(t *testing.T) {
	photo := &gogram.Message{MediaType: "photo", Text: "caption", Caption: "caption"}
	if !Photo(photo) || Video(photo) || !Caption(photo) || !Text(photo) {
		t.Fatal("photo filters")
	}
	if !MediaOf("photo", "video")(photo) || MediaOf("video")(photo) {
		t.Fatal("MediaOf")
	}
	joined := &gogram.Message{Service: true, Action: "messageActionChatAddUser"}
	if !NewChatMembers(joined) || LeftChatMember(joined) || PinnedMessage(joined) {
		t.Fatal("service filters")
	}
	migrated := &gogram.Message{Service: true, Action: "messageActionChannelMigrateFrom"}
	if !Migrate(migrated) || !MigrateFrom(migrated) || MigrateTo(migrated) {
		t.Fatal("migrate filters")
	}
}

func TestForwardReplyAndEditFilters(t *testing.T) {
	fwd := &gogram.Message{Forwarded: true, ForwardedFromID: 99}
	if !Forwarded(fwd) || !ForwardFromChatID(99)(fwd) || !ForwardFromUserID(99)(fwd) {
		t.Fatal("forward filters")
	}
	if ForwardFromChatID(98)(fwd) {
		t.Fatal("forward from other chat")
	}
	reply := &gogram.Message{ReplyToMessageID: 3}
	if !Reply(reply) || Reply(msg("x")) {
		t.Fatal("reply filter")
	}
	edited := &gogram.Message{EditDate: time.Unix(1700000000, 0)}
	if !Edited(edited) || Edited(msg("x")) {
		t.Fatal("edited filter")
	}
	via := &gogram.Message{ViaBotID: 12}
	if !ViaBot(via) || ViaBot(msg("x")) {
		t.Fatal("via bot filter")
	}
}

func TestEntityFilters(t *testing.T) {
	m := &gogram.Message{
		Text:            "bold",
		Entities:        []gogram.MessageEntity{{Type: "bold"}},
		Caption:         "cap",
		CaptionEntities: []gogram.MessageEntity{{Type: "italic"}},
	}
	if !Entities(m) || !Entity("bold")(m) || Entity("code")(m) {
		t.Fatal("entity filters")
	}
	if !CaptionEntities(m) || !CaptionEntity("italic")(m) || CaptionEntity("bold")(m) {
		t.Fatal("caption entity filters")
	}
	if !AnyEntities(m) || !AnyEntity("italic")(m) || AnyEntity("code")(m) {
		t.Fatal("any entity filters")
	}
}

func TestComposition(t *testing.T) {
	m := &gogram.Message{Text: "/start", ChatID: 5, FromID: 7, ChatType: "private"}
	f := And(Command, Private, Not(Equal("/help")))
	if !f(m) {
		t.Fatal("composition should pass")
	}
	if Or(Edited, Equal("/nope"))(m) {
		t.Fatal("composition should fail")
	}
}
