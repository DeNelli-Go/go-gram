package ext

import (
	"context"
	"strings"
	"testing"

	gogram "denelli.in/gogram/gogram"
)

func userMsg(chat, user int64, text string) *Context {
	return &Context{Message: &gogram.Message{Text: text, ChatID: chat, FromID: user, ChatType: "private"}}
}

func TestConversationFlow(t *testing.T) {
	var got []string
	entry := []Handler{NewCommand("subscribe", func(_ context.Context, c *Context) error {
		got = append(got, "entry")
		return NextState("awaiting_email")
	})}
	states := map[string][]Handler{
		"awaiting_email": {
			NewMessage(nil, func(_ context.Context, c *Context) error {
				got = append(got, "email:"+c.Message.Text)
				return EndConversation()
			}),
		},
	}
	ends := []Handler{NewCommand("cancel", func(_ context.Context, c *Context) error {
		got = append(got, "cancel")
		return EndConversation()
	})}
	conv := NewConversation(entry, states, ends, nil)
	ctx := context.Background()

	if conv.Check(userMsg(1, 2, "/subscribe")) != true {
		t.Fatal("entry should match")
	}
	if err := conv.Handle(ctx, userMsg(1, 2, "/subscribe")); err != nil {
		t.Fatal(err)
	}
	if st, ok := conv.State(userMsg(1, 2, "")); !ok || st != "awaiting_email" {
		t.Fatalf("state %q %v", st, ok)
	}
	if err := conv.Handle(ctx, userMsg(1, 2, "me@example.com")); err != nil {
		t.Fatal(err)
	}
	if _, ok := conv.State(userMsg(1, 2, "")); ok {
		t.Fatal("state should be gone after the end")
	}
	if conv.Check(userMsg(1, 2, "me@example.com")) {
		t.Fatal("finished dialog should not take messages")
	}
	if strings.Join(got, ",") != "entry,email:me@example.com" {
		t.Fatalf("got %v", got)
	}
}

func TestConversationCancelInAnyState(t *testing.T) {
	entry := []Handler{NewCommand("subscribe", func(_ context.Context, c *Context) error {
		return NextState("awaiting_email")
	})}
	states := map[string][]Handler{
		"awaiting_email": {NewMessage(nil, func(_ context.Context, c *Context) error { return nil })},
	}
	var cancelled bool
	ends := []Handler{NewCommand("cancel", func(_ context.Context, c *Context) error {
		cancelled = true
		return EndConversation()
	})}
	conv := NewConversation(entry, states, ends, nil)
	ctx := context.Background()
	_ = conv.Handle(ctx, userMsg(1, 2, "/subscribe"))
	if err := conv.Handle(ctx, userMsg(1, 2, "/cancel")); err != nil {
		t.Fatal(err)
	}
	if !cancelled {
		t.Fatal("cancel did not run")
	}
	if _, ok := conv.State(userMsg(1, 2, "")); ok {
		t.Fatal("state should be cleared")
	}
}

func TestConversationIsolation(t *testing.T) {
	entry := []Handler{NewCommand("go", func(_ context.Context, c *Context) error { return NextState("wait") })}
	states := map[string][]Handler{"wait": {NewMessage(nil, func(_ context.Context, c *Context) error { return nil })}}
	conv := NewConversation(entry, states, nil, nil)
	ctx := context.Background()
	_ = conv.Handle(ctx, userMsg(1, 2, "/go"))
	if _, ok := conv.State(userMsg(1, 3, "")); ok {
		t.Fatal("another user must not inherit the dialog")
	}
	if conv.Check(userMsg(1, 3, "hello")) {
		t.Fatal("another user's message should not match the dialog")
	}
}

func TestConversationLeavesOtherMessages(t *testing.T) {
	entry := []Handler{NewCommand("go", func(_ context.Context, c *Context) error { return nil })}
	conv := NewConversation(entry, nil, nil, nil)
	if conv.Check(userMsg(1, 2, "plain text")) {
		t.Fatal("plain text is not for the dialog")
	}
}

func TestHelpText(t *testing.T) {
	h := NewHelp("Commands")
	h.Add("start", "start the bot")
	h.Add("echo", "repeat text")
	h.Command("count", "press a button", func(context.Context, *Context) error { return nil })
	want := "Commands\n/start - start the bot\n/echo - repeat text\n/count - press a button"
	if h.Text() != want {
		t.Fatalf("help text:\n%s", h.Text())
	}
	if !h.Handler().Check(&Context{Message: &gogram.Message{Text: "/help", ChatID: 1, FromID: 2}}) {
		t.Fatal("help handler should take /help")
	}
	if got := h.Commands(); strings.Join(got, ",") != "count,echo,start" {
		t.Fatalf("commands %v", got)
	}
}

func TestStartPayload(t *testing.T) {
	c := &Context{Message: &gogram.Message{Text: "/start ref-42"}}
	if StartPayload(c) != "ref-42" {
		t.Fatalf("payload %q", StartPayload(c))
	}
	if StartPayload(&Context{Message: &gogram.Message{Text: "/start"}}) != "" {
		t.Fatal("empty payload expected")
	}
	if StartPayload(&Context{Message: &gogram.Message{Text: "/help x"}}) != "" {
		t.Fatal("only /start carries a payload")
	}
	if (&gogram.Message{Text: "/start@mybot abc"}).StartPayload() != "abc" {
		t.Fatal("message StartPayload")
	}
}
