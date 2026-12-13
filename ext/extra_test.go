package ext

import (
	"context"
	"strings"
	"testing"

	gogram "denelli.in/gogram/gogram"
)

func rec(got *[]string, name string) HandlerFunc {
	return func(context.Context, *Context) error {
		*got = append(*got, name)
		return nil
	}
}

func TestExtraHandlerKinds(t *testing.T) {
	var got []string
	d := NewDispatcher()
	d.Add(NewInlineQuery(rec(&got, "inline")))
	d.Add(NewChosenInlineResult(rec(&got, "chosen")))
	d.Add(NewPoll(rec(&got, "poll")))
	d.Add(NewPollAnswer(rec(&got, "vote")))
	d.Add(NewChatMember(rec(&got, "member")))
	d.Add(NewJoinRequest(rec(&got, "join")))
	d.Add(NewReaction(rec(&got, "reaction")))
	d.Add(NewShipping(rec(&got, "shipping")))
	d.Add(NewPreCheckout(rec(&got, "precheckout")))
	d.Add(NewBusinessConnection(rec(&got, "business")))
	ctx := context.Background()
	d.Process(ctx, &Context{InlineQuery: &gogram.InlineQuery{Query: "x", FromID: 7}})
	d.Process(ctx, &Context{ChosenInlineResult: &gogram.ChosenInlineResult{ResultID: "r"}})
	d.Process(ctx, &Context{Poll: &gogram.Poll{ID: 1}})
	d.Process(ctx, &Context{PollAnswer: &gogram.PollAnswer{PollID: 1}})
	d.Process(ctx, &Context{ChatMember: &gogram.ChatMemberUpdated{UserID: 3}})
	d.Process(ctx, &Context{JoinRequest: &gogram.ChatJoinRequest{FromID: 3}})
	d.Process(ctx, &Context{Reaction: &gogram.MessageReaction{MessageID: 4}})
	d.Process(ctx, &Context{Shipping: &gogram.ShippingQuery{ID: 5}})
	d.Process(ctx, &Context{PreCheckout: &gogram.PreCheckoutQuery{ID: 6}})
	d.Process(ctx, &Context{Business: &gogram.BusinessConnection{ID: "c"}})
	want := "inline,chosen,poll,vote,member,join,reaction,shipping,precheckout,business"
	if strings.Join(got, ",") != want {
		t.Fatalf("got %v", got)
	}
	if d.Process(ctx, msg("hi")) {
		t.Fatal("extra handlers took a plain message")
	}
	if d.Process(ctx, cb("count:up")) {
		t.Fatal("extra handlers took a callback query")
	}
}

func TestMyChatMemberOnlyWhenMine(t *testing.T) {
	var got []string
	d := NewDispatcher()
	d.Add(NewMyChatMember(rec(&got, "mine")))
	d.AddToGroup(1, NewChatMember(rec(&got, "any")))
	ctx := context.Background()
	d.Process(ctx, &Context{ChatMember: &gogram.ChatMemberUpdated{UserID: 7, Mine: true}})
	d.Process(ctx, &Context{ChatMember: &gogram.ChatMemberUpdated{UserID: 8}})
	if strings.Join(got, ",") != "mine,any,any" {
		t.Fatalf("got %v", got)
	}
}

func TestIDsOnExtraContexts(t *testing.T) {
	cases := []struct {
		name string
		ctx  *Context
		chat int64
		from int64
	}{
		{"inline", &Context{InlineQuery: &gogram.InlineQuery{FromID: 11}}, 0, 11},
		{"chosen", &Context{ChosenInlineResult: &gogram.ChosenInlineResult{FromID: 12}}, 0, 12},
		{"poll", &Context{Poll: &gogram.Poll{ChatID: 21}}, 21, 0},
		{"vote", &Context{PollAnswer: &gogram.PollAnswer{FromID: 13}}, 0, 13},
		{"member", &Context{ChatMember: &gogram.ChatMemberUpdated{ChatID: 22, FromID: 14}}, 22, 14},
		{"join", &Context{JoinRequest: &gogram.ChatJoinRequest{ChatID: 23, FromID: 15}}, 23, 15},
		{"reaction", &Context{Reaction: &gogram.MessageReaction{ChatID: 24, FromID: 16}}, 24, 16},
		{"shipping", &Context{Shipping: &gogram.ShippingQuery{FromID: 17}}, 0, 17},
		{"precheckout", &Context{PreCheckout: &gogram.PreCheckoutQuery{FromID: 18}}, 0, 18},
		{"business", &Context{Business: &gogram.BusinessConnection{UserID: 19}}, 0, 19},
	}
	for _, tc := range cases {
		if tc.ctx.ChatID() != tc.chat || tc.ctx.FromID() != tc.from {
			t.Fatalf("%s: chat %d from %d", tc.name, tc.ctx.ChatID(), tc.ctx.FromID())
		}
	}
}
