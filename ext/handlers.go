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
