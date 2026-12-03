package gogram

import "testing"

func TestUserFromObject(t *testing.T) {
	o := TL("user", "id", int64(42), "first_name", "Ada", "last_name", "L", "username", "ada", "bot", true)
	u := userFromObject(o)
	if u == nil || u.ID != 42 || u.Name() != "Ada L" || u.Username != "ada" || !u.Bot {
		t.Fatalf("%+v", u)
	}
	if u.Mention() != `<a href="tg://user?id=42">Ada L</a>` {
		t.Fatalf("%s", u.Mention())
	}
	if userFromObject(TL("channel", "id", int64(1))) != nil {
		t.Fatal("channel is not a user")
	}
}

func TestChatFromObject(t *testing.T) {
	ch := chatFromObject(TL("chat", "id", int64(7), "title", "Gang", "participants_count", 5))
	if ch == nil || ch.ID != -7 || ch.Type != ChatGroup || ch.Title != "Gang" || ch.MembersCount != 5 {
		t.Fatalf("%+v", ch)
	}
	mega := chatFromObject(TL("channel", "id", int64(9), "title", "Mega", "megagroup", true, "username", "mega"))
	if mega == nil || mega.ID != channelBase-9 || mega.Type != ChatSupergroup || mega.Username != "mega" {
		t.Fatalf("%+v", mega)
	}
	bc := chatFromObject(TL("channel", "id", int64(4), "title", "News"))
	if bc.Type != ChatChannel {
		t.Fatalf("%+v", bc)
	}
}

func TestEntitiesFromObjects(t *testing.T) {
	list := []any{
		TL("messageEntityBold", "offset", 0, "length", 2),
		TL("messageEntityTextUrl", "offset", 3, "length", 4, "url", "https://x"),
		TL("messageEntityMentionName", "offset", 0, "length", 1, "user_id", int64(9)),
		"not-an-object",
	}
	ents := entitiesFromObjects(list)
	if len(ents) != 3 {
		t.Fatalf("%v", ents)
	}
	if ents[0].Type != "bold" || ents[1].Type != "text_url" || ents[1].URL != "https://x" || ents[2].UserID != 9 {
		t.Fatalf("%v", ents)
	}
}

func TestMessageFromFullObject(t *testing.T) {
	c := &Client{}
	m := c.messageFrom(TL("message", "id", 10, "peer_id", TL("peerUser", "user_id", int64(7)),
		"from_id", TL("peerUser", "user_id", int64(7)), "message", "hi", "date", 1700000000,
		"reply_to", TL("messageReplyHeader", "reply_to_msg_id", 4),
		"entities", []any{TL("messageEntityBold", "offset", 0, "length", 2)},
		"media", TL("messageMediaPhoto", "photo", TL("photo", "id", int64(1)))))
	if m.ChatID != 7 || m.FromID != 7 || m.ReplyToMessageID != 4 || m.MediaType != "photo" {
		t.Fatalf("%+v", m)
	}
	if len(m.Entities) != 1 || m.Entities[0].Type != "bold" {
		t.Fatalf("%v", m.Entities)
	}
}

func TestToCallback(t *testing.T) {
	c := &Client{}
	q := c.toCallback(TL("updateBotCallbackQuery", "query_id", int64(3), "user_id", int64(8),
		"peer", TL("peerChat", "chat_id", int64(6)), "msg_id", 12, "data", []byte("menu:1")))
	if q == nil || q.ChatID != -6 || q.MessageID != 12 || string(q.Data) != "menu:1" || q.Inline {
		t.Fatalf("%+v", q)
	}
	wrapped := c.toCallback(TL("updates", "updates", []any{
		TL("updateInlineBotCallbackQuery", "query_id", int64(1), "user_id", int64(2), "data", []byte("x"))}))
	if wrapped == nil || !wrapped.Inline || string(wrapped.Data) != "x" {
		t.Fatalf("%+v", wrapped)
	}
}

func TestMediaTypeDocument(t *testing.T) {
	c := &Client{}
	m := c.messageFrom(TL("message", "id", 1, "peer_id", TL("peerChat", "chat_id", int64(3)), "date", 1,
		"media", TL("messageMediaDocument", "document", TL("document", "id", int64(1),
			"attributes", []any{TL("documentAttributeAudio", "voice", true)}))))
	if m.MediaType != "voice" {
		t.Fatalf("%s", m.MediaType)
	}
}
