package gogram

import "testing"

// Service messages must surface with their action so bots can greet joins.
func TestServiceMessageParsing(t *testing.T) {
	u := TL("updateNewMessage", "message", TL("messageService",
		"id", 5, "out", false, "date", int64(1730000000),
		"peer_id", TL("peerChat", "chat_id", int64(7)),
		"from_id", TL("peerUser", "user_id", int64(9)),
		"action", TL("messageActionChatAddUser", "users", []any{int64(42)})))
	c := &Client{}
	ms := c.toMessages(u)
	if len(ms) != 1 {
		t.Fatalf("want 1 message, got %d", len(ms))
	}
	m := ms[0]
	if !m.Service || m.Action != "messageActionChatAddUser" {
		t.Fatalf("service parse: %+v", m)
	}
	if m.ChatID != -7 || m.FromID != 9 {
		t.Fatalf("peers: chat %d from %d", m.ChatID, m.FromID)
	}
	if len(m.ActionUsers) != 1 || m.ActionUsers[0].(int64) != 42 {
		t.Fatalf("action users: %v", m.ActionUsers)
	}
}

// A command sent as a reply arrives through the short update forms in busy
// chats, and the reply header lives on the update itself there. Without it the
// bot cannot tell a reply from a message sent on its own.
func TestShortUpdateReplyHeader(t *testing.T) {
	c := &Client{selfID: 9}
	u := TL("updateShortMessage", "id", int64(70), "user_id", int64(9), "out", true,
		"date", int64(1730000000), "message", "/filter cats",
		"reply_to", TL("messageReplyHeader", "reply_to_msg_id", int64(69)))
	ms := c.toMessages(u)
	if len(ms) != 1 {
		t.Fatalf("want 1 message, got %d", len(ms))
	}
	if ms[0].ReplyToMessageID != 69 {
		t.Fatalf("short message reply id: %d", ms[0].ReplyToMessageID)
	}

	cu := TL("updateShortChatMessage", "id", int64(88), "chat_id", int64(1234), "from_id", int64(9),
		"date", int64(1730000000), "message", "/filter cats",
		"reply_to", TL("messageReplyHeader", "reply_to_msg_id", int64(87)))
	ms = c.toMessages(cu)
	if len(ms) != 1 || ms[0].ReplyToMessageID != 87 || ms[0].ChatID != -1234 {
		t.Fatalf("short chat message: %+v", ms[0])
	}

	// No reply header: the field stays empty and nothing panics.
	plain := TL("updateShortChatMessage", "id", int64(90), "chat_id", int64(1234), "from_id", int64(9),
		"date", int64(1730000000), "message", "/filter cats")
	if ms = c.toMessages(plain); ms[0].ReplyToMessageID != 0 {
		t.Fatalf("plain message reply id: %d", ms[0].ReplyToMessageID)
	}
}
