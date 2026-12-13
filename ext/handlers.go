package ext

import (
	"context"
	"strings"

	gogram "denelli.in/gogram/gogram"
)

type funcHandler struct {
	name  string
	check func(*Context) bool
	fn    HandlerFunc
}

func (h *funcHandler) Name() string                                 { return h.name }
func (h *funcHandler) Check(c *Context) bool                        { return h.check(c) }
func (h *funcHandler) Handle(ctx context.Context, c *Context) error { return h.fn(ctx, c) }

// NewCommand handles "/name" messages. The name is matched without the
// slash and without a "@botname" suffix, case-insensitively.
func NewCommand(name string, fn HandlerFunc) Handler {
	name = strings.ToLower(strings.TrimPrefix(name, "/"))
	return &funcHandler{
		name: "command:" + name,
		check: func(c *Context) bool {
			if c.Message == nil {
				return false
			}
			n, _, ok := c.Message.Command()
			return ok && n == name
		},
		fn: fn,
	}
}

// NewMessage handles messages that pass the filter. A nil filter takes every
// message.
func NewMessage(filter gogram.Filter, fn HandlerFunc) Handler {
	return &funcHandler{
		name: "message",
		check: func(c *Context) bool {
			return c.Message != nil && (filter == nil || filter(c.Message))
		},
		fn: fn,
	}
}

// NewCallback handles inline button presses whose data starts with one of
// the prefixes. With no prefix it takes every callback query.
func NewCallback(fn HandlerFunc, prefixes ...string) Handler {
	return &funcHandler{
		name: "callback",
		check: func(c *Context) bool {
			if c.Callback == nil {
				return false
			}
			if len(prefixes) == 0 {
				return true
			}
			data := string(c.Callback.Data)
			for _, p := range prefixes {
				if strings.HasPrefix(data, p) {
					return true
				}
			}
			return false
		},
		fn: fn,
	}
}

// NewAny handles every update that the check function accepts.
func NewAny(name string, check func(*Context) bool, fn HandlerFunc) Handler {
	return &funcHandler{name: name, check: check, fn: fn}
}

func newExtra(name string, check func(*Context) bool, fn HandlerFunc) Handler {
	return &funcHandler{name: name, check: check, fn: fn}
}

// NewInlineQuery handles inline queries.
func NewInlineQuery(fn HandlerFunc) Handler {
	return newExtra("inline_query", func(c *Context) bool { return c.InlineQuery != nil }, fn)
}

// NewChosenInlineResult handles a result picked from a bot's inline results.
func NewChosenInlineResult(fn HandlerFunc) Handler {
	return newExtra("chosen_inline_result", func(c *Context) bool { return c.ChosenInlineResult != nil }, fn)
}

// NewPoll handles polls and their updated results.
func NewPoll(fn HandlerFunc) Handler {
	return newExtra("poll", func(c *Context) bool { return c.Poll != nil }, fn)
}

// NewPollAnswer handles single votes in a poll.
func NewPollAnswer(fn HandlerFunc) Handler {
	return newExtra("poll_answer", func(c *Context) bool { return c.PollAnswer != nil }, fn)
}

// NewChatMember handles membership changes in a chat the bot is in.
func NewChatMember(fn HandlerFunc) Handler {
	return newExtra("chat_member", func(c *Context) bool { return c.ChatMember != nil }, fn)
}

// NewMyChatMember handles changes to the bot's own membership only.
func NewMyChatMember(fn HandlerFunc) Handler {
	return newExtra("my_chat_member", func(c *Context) bool {
		return c.ChatMember != nil && c.ChatMember.Mine
	}, fn)
}

// NewJoinRequest handles requests to join a chat through an invite link.
func NewJoinRequest(fn HandlerFunc) Handler {
	return newExtra("join_request", func(c *Context) bool { return c.JoinRequest != nil }, fn)
}

// NewReaction handles reactions added to or removed from a message.
func NewReaction(fn HandlerFunc) Handler {
	return newExtra("message_reaction", func(c *Context) bool { return c.Reaction != nil }, fn)
}

// NewShipping handles shipping questions during checkout.
func NewShipping(fn HandlerFunc) Handler {
	return newExtra("shipping_query", func(c *Context) bool { return c.Shipping != nil }, fn)
}

// NewPreCheckout handles the last step before a payment.
func NewPreCheckout(fn HandlerFunc) Handler {
	return newExtra("pre_checkout", func(c *Context) bool { return c.PreCheckout != nil }, fn)
}

// NewBusinessConnection handles business account connections.
func NewBusinessConnection(fn HandlerFunc) Handler {
	return newExtra("business_connection", func(c *Context) bool { return c.Business != nil }, fn)
}
