package ext

import (
	"context"
	"errors"
	"strings"

	gogram "denelli.in/gogram/gogram"
)

// Context is one incoming update. Exactly one of the update fields is set.
type Context struct {
	Client   *gogram.Client
	Message  *gogram.Message
	Callback *gogram.CallbackQuery

	InlineQuery        *gogram.InlineQuery
	ChosenInlineResult *gogram.ChosenInlineResult
	Poll               *gogram.Poll
	PollAnswer         *gogram.PollAnswer
	ChatMember         *gogram.ChatMemberUpdated
	JoinRequest        *gogram.ChatJoinRequest
	Reaction           *gogram.MessageReaction
	Shipping           *gogram.ShippingQuery
	PreCheckout        *gogram.PreCheckoutQuery
	Business           *gogram.BusinessConnection

	values map[string]any
}

// ChatID is the chat the update came from, or 0.
func (c *Context) ChatID() int64 {
	switch {
	case c.Message != nil:
		return c.Message.ChatID
	case c.Callback != nil:
		return c.Callback.ChatID
	case c.Poll != nil:
		return c.Poll.ChatID
	case c.ChatMember != nil:
		return c.ChatMember.ChatID
	case c.JoinRequest != nil:
		return c.JoinRequest.ChatID
	case c.Reaction != nil:
		return c.Reaction.ChatID
	}
	return 0
}

// FromID is the user the update came from, or 0.
func (c *Context) FromID() int64 {
	switch {
	case c.Message != nil:
		return c.Message.FromID
	case c.Callback != nil:
		return c.Callback.FromID
	case c.InlineQuery != nil:
		return c.InlineQuery.FromID
	case c.ChosenInlineResult != nil:
		return c.ChosenInlineResult.FromID
	case c.PollAnswer != nil:
		return c.PollAnswer.FromID
	case c.ChatMember != nil:
		return c.ChatMember.FromID
	case c.JoinRequest != nil:
		return c.JoinRequest.FromID
	case c.Reaction != nil:
		return c.Reaction.FromID
	case c.Shipping != nil:
		return c.Shipping.FromID
	case c.PreCheckout != nil:
		return c.PreCheckout.FromID
	case c.Business != nil:
		return c.Business.UserID
	}
	return 0
}

// Args splits the arguments of a command message on spaces. It is empty for
// anything that is not a command.
func (c *Context) Args() []string {
	if c.Message == nil {
		return nil
	}
	_, args, ok := c.Message.Command()
	if !ok {
		return nil
	}
	return strings.Fields(args)
}

// Set stores a value for later handlers and middleware of the same update.
func (c *Context) Set(key string, v any) {
	if c.values == nil {
		c.values = map[string]any{}
	}
	c.values[key] = v
}

// Get returns a value stored with Set.
func (c *Context) Get(key string) (any, bool) {
	v, ok := c.values[key]
	return v, ok
}

// Reply answers the message, or acknowledges the callback query with text.
func (c *Context) Reply(ctx context.Context, text string, opts ...gogram.SendOption) error {
	switch {
	case c.Message != nil:
		_, err := c.Message.Reply(ctx, text, opts...)
		return err
	case c.Callback != nil:
		return c.Callback.Answer(ctx, text, false)
	}
	return errors.New("ext: update has nothing to reply to")
}

// Handler decides whether it wants an update and handles it.
type Handler interface {
	// Name identifies the handler in logs and error reports.
	Name() string
	// Check reports whether the handler takes this update.
	Check(c *Context) bool
	// Handle processes the update. It may return ErrEndGroups or
	// ErrContinueGroups to steer the dispatcher.
	Handle(ctx context.Context, c *Context) error
}

// HandlerFunc is the shape of handler callbacks.
type HandlerFunc func(ctx context.Context, c *Context) error

// Middleware wraps a HandlerFunc.
type Middleware func(next HandlerFunc) HandlerFunc

var (
	// ErrEndGroups stops the dispatcher from trying later groups.
	ErrEndGroups = errors.New("ext: end groups")
	// ErrContinueGroups is the explicit way to say "handled, keep going to
	// the next group". It is not reported to the error handler.
	ErrContinueGroups = errors.New("ext: continue groups")
)
