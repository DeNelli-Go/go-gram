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
