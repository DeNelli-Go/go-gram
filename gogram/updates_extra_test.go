package gogram

import (
	"context"
	"testing"
	"time"
)

func TestInlineQueryFields(t *testing.T) {
	o := TL("updateBotInlineQuery", "query_id", int64(99), "user_id", int64(7),
		"query", "cats", "offset", "next", "peer_type", TL("inlineQueryPeerTypeMegagroup"))
	q := inlineQueryFrom(o, &Client{})
	if q == nil {
		t.Fatal("no inline query")
	}
	if q.ID != 99 || q.FromID != 7 || q.Query != "cats" || q.Offset != "next" || q.ChatType != "group" {
		t.Fatalf("%+v", q)
	}
}

func TestChosenInlineResultFields(t *testing.T) {
	o := TL("updateBotInlineSend", "user_id", int64(7), "query", "cats", "id", "res-1",
		"msg_id", TL("inputBotInlineMessageID", "dc_id", int32(2), "id", int64(5), "access_hash", int64(6)))
	r := chosenInlineResultFrom(o)
	if r == nil || r.ResultID != "res-1" || r.FromID != 7 || r.Query != "cats" || r.InlineMessageID == nil {
		t.Fatalf("%+v", r)
	}
}

func TestPollWithVotes(t *testing.T) {
	poll := TL("poll", "id", int64(11), "question", "Best?", "answers", []any{
		TL("pollAnswer", "text", "A", "option", []byte{1}),
		TL("pollAnswer", "text", "B", "option", []byte{2}),
	})
	results := TL("pollResults", "results", []any{
		TL("pollAnswerVoter", "option", []byte{1}, "voters", int64(3)),
	}, "total_voters", int64(3))
	o := TL("updateMessagePoll", "poll_id", int64(11), "poll", poll, "results", results,
		"peer", TL("peerUser", "user_id", int64(7)), "msg_id", int64(42))
	p := pollFrom(o)
	if p == nil {
		t.Fatal("no poll")
	}
	if p.ID != 11 || p.Question != "Best?" || p.ChatID != 7 || p.MessageID != 42 || p.TotalVoters != 3 {
		t.Fatalf("%+v", p)
	}
	if len(p.Options) != 2 || p.Options[0].Text != "A" || p.Options[0].Voters != 3 || p.Options[1].Voters != 0 {
		t.Fatalf("options %+v", p.Options)
	}
}

func TestPollAnswerFields(t *testing.T) {
	o := TL("updateMessagePollVote", "poll_id", int64(11), "peer", TL("peerUser", "user_id", int64(8)),
		"options", []any{[]byte{2}})
	a := pollAnswerFrom(o)
	if a == nil || a.PollID != 11 || a.FromID != 8 || len(a.Options) != 1 || a.Options[0][0] != 2 {
		t.Fatalf("%+v", a)
	}
}

func TestChatMemberUpdates(t *testing.T) {
	prev := TL("chatParticipant", "user_id", int64(7), "inviter_id", int64(9), "date", int64(1))
	next := TL("chatParticipantAdmin", "user_id", int64(7), "inviter_id", int64(9), "date", int64(1), "can_edit", true)
	c := &Client{selfID: 7}
	m := chatMemberFrom(TL("updateChatParticipant", "chat_id", int64(50), "date", int64(1700000000),
		"actor_id", int64(9), "user_id", int64(7), "prev_participant", prev, "new_participant", next), c)
	if m == nil {
		t.Fatal("no chat member update")
	}
	if m.ChatID != -50 || m.FromID != 9 || m.UserID != 7 || m.OldStatus != "member" || m.NewStatus != "administrator" || !m.Mine {
		t.Fatalf("%+v", m)
	}
	if !m.Date.Equal(time.Unix(1700000000, 0)) {
		t.Fatalf("date %v", m.Date)
	}
	banned := TL("channelParticipantBanned", "left", true, "peer", TL("peerUser", "user_id", int64(7)),
		"kicked_by", int64(9), "date", int64(2), "banned_rights", TL("chatBannedRights", "until_date", int64(0)))
	m = chatMemberFrom(TL("updateChannelParticipant", "channel_id", int64(77), "date", int64(3),
		"actor_id", int64(9), "user_id", int64(7), "new_participant", banned), &Client{})
	if m.ChatID != channelBase-77 || m.NewStatus != "kicked" || m.OldStatus != "left" || m.Mine {
		t.Fatalf("%+v", m)
	}
}

func TestChatJoinRequestFields(t *testing.T) {
	o := TL("updateBotChatInviteRequester", "peer", TL("peerChannel", "channel_id", int64(77)),
		"date", int64(1700000000), "user_id", int64(8), "about", "let me in",
		"invite", TL("chatInviteExported", "link", "https://t.me/+abc"))
	r := chatJoinRequestFrom(o)
	if r == nil || r.ChatID != channelBase-77 || r.FromID != 8 || r.About != "let me in" || r.InviteLink != "https://t.me/+abc" {
		t.Fatalf("%+v", r)
	}
}

func TestMessageReactionFields(t *testing.T) {
	o := TL("updateBotMessageReaction", "peer", TL("peerUser", "user_id", int64(7)), "msg_id", int64(42),
		"date", int64(1700000000), "actor", TL("peerUser", "user_id", int64(8)),
		"old_reactions", []any{}, "new_reactions", []any{TL("reactionEmoji", "emoticon", "thumbs up")})
	r := messageReactionFrom(o)
	if r == nil || r.ChatID != 7 || r.MessageID != 42 || r.FromID != 8 || len(r.Old) != 0 {
		t.Fatalf("%+v", r)
	}
	if len(r.New) != 1 || r.New[0] != "thumbs up" {
		t.Fatalf("new %v", r.New)
	}
}

func TestShippingAndPreCheckoutFields(t *testing.T) {
	s := shippingQueryFrom(TL("updateBotShippingQuery", "query_id", int64(5), "user_id", int64(7),
		"payload", []byte("order-1"), "shipping_address", TL("postAddress",
			"street_line1", "1 Main Road", "city", "Kozhikode", "state", "KL", "post_code", "673001", "country_iso2", "IN")), &Client{})
	if s == nil || s.ID != 5 || s.FromID != 7 || s.Payload != "order-1" || s.Address.City != "Kozhikode" || s.Address.Country != "IN" {
		t.Fatalf("%+v", s)
	}
	p := preCheckoutQueryFrom(TL("updateBotPrecheckoutQuery", "query_id", int64(6), "user_id", int64(7),
		"payload", []byte("order-1"), "currency", "INR", "total_amount", int64(19900), "shipping_option_id", "std"), &Client{})
	if p == nil || p.ID != 6 || p.Currency != "INR" || p.TotalAmount != 19900 || p.ShippingOptionID != "std" {
		t.Fatalf("%+v", p)
	}
}

func TestBusinessConnectionFields(t *testing.T) {
	o := TL("updateBotBusinessConnect", "connection", TL("botBusinessConnection", "connection_id", "conn-1",
		"user_id", int64(7), "dc_id", int32(2), "date", int64(1700000000)))
	b := businessConnectionFrom(o)
	if b == nil || b.ID != "conn-1" || b.UserID != 7 || b.DCID != 2 || !b.Enabled {
		t.Fatalf("%+v", b)
	}
}

func TestDispatchRoutesExtraUpdates(t *testing.T) {
	c := &Client{}
	got := make(chan *InlineQuery, 1)
	c.OnInlineQuery(func(_ context.Context, q *InlineQuery) { got <- q })
	batch := TL("updates", "updates", []any{
		TL("updateBotInlineQuery", "query_id", int64(1), "user_id", int64(2), "query", "hi"),
	}, "users", []any{}, "chats", []any{}, "seq", 0, "date", 1)
	c.dispatch(context.Background(), batch)
	select {
	case q := <-got:
		if q.Query != "hi" || q.ID != 1 {
			t.Fatalf("%+v", q)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("handler not called")
	}
}

func TestSessionRestoresSelfID(t *testing.T) {
	c := &Client{}
	c.loadSessionData(sessionData{UserID: 4242, IsBot: true})
	if c.selfID != 4242 {
		t.Fatalf("selfID %d", c.selfID)
	}
	m := chatMemberFrom(TL("updateChatParticipant", "chat_id", int64(50), "date", int64(1),
		"actor_id", int64(4242), "user_id", int64(4242),
		"new_participant", TL("chatParticipant", "user_id", int64(4242), "inviter_id", int64(9), "date", int64(1))), c)
	if !m.Mine {
		t.Fatal("own membership should be Mine after a session restart")
	}
}

func TestMessageFromExtraFields(t *testing.T) {
	c := &Client{}
	m := c.messageFrom(TL("message", "id", int64(1),
		"peer_id", TL("peerUser", "user_id", int64(7)),
		"from_id", TL("peerUser", "user_id", int64(8)),
		"date", int64(1700000000), "message", "a caption",
		"media", TL("messageMediaPhoto", "photo", TL("photo", "id", int64(1), "access_hash", int64(2),
			"file_reference", []byte{}, "date", int64(1), "sizes", []any{})),
		"fwd_from", TL("messageFwdHeader", "from_id", TL("peerChannel", "channel_id", int64(5)), "date", int64(2)),
		"edit_date", int64(1700000100)))
	if m.Caption != "a caption" || m.Text != "a caption" {
		t.Fatalf("caption %q text %q", m.Caption, m.Text)
	}
	if m.MediaType != "photo" || m.ChatType != "private" {
		t.Fatalf("media %q chat type %q", m.MediaType, m.ChatType)
	}
	if !m.Forwarded || m.ForwardedFromID != channelBase-5 {
		t.Fatalf("forwarded %v from %d", m.Forwarded, m.ForwardedFromID)
	}
	if m.EditDate.IsZero() {
		t.Fatal("edit date not parsed")
	}
}
