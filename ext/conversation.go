package ext

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
)

// ConversationStore keeps the state of each dialog. The in-memory store is the
// default; pass your own in ConversationOpts to keep state across restarts.
type ConversationStore interface {
	Get(key string) (string, bool)
	Set(key, state string)
	Delete(key string)
}

// MemoryStore is a ConversationStore held in memory.
type MemoryStore struct {
	mu sync.Mutex
	m  map[string]string
}

// NewMemoryStore returns an empty in-memory store.
func NewMemoryStore() *MemoryStore { return &MemoryStore{m: map[string]string{}} }

// Get returns the state stored for a key.
func (s *MemoryStore) Get(key string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.m[key]
	return v, ok
}

// Set stores the state for a key.
func (s *MemoryStore) Set(key, state string) {
	s.mu.Lock()
	s.m[key] = state
	s.mu.Unlock()
}

// Delete forgets a key.
func (s *MemoryStore) Delete(key string) {
	s.mu.Lock()
	delete(s.m, key)
	s.mu.Unlock()
}

// ConversationOpts tunes a conversation handler.
type ConversationOpts struct {
	// Store keeps the state. Defaults to a new in-memory store.
	Store ConversationStore
	// Key names the dialog. Defaults to the chat and the user together.
	Key func(*Context) string
}

type nextStateError struct{ name string }

func (e *nextStateError) Error() string { return "ext: next state " + e.name }

// NextState moves the conversation to another state.
func NextState(name string) error { return &nextStateError{name: name} }

// ErrEndConversation ends the dialog and forgets its state.
var ErrEndConversation = errors.New("ext: end conversation")

// EndConversation ends the dialog.
func EndConversation() error { return ErrEndConversation }

// Conversation is a dialog with memory: entry handlers start it, each state has
// its own handlers, and the handlers move between states by returning
// NextState or EndConversation.
type Conversation struct {
	entry  []Handler
	states map[string][]Handler
	ends   []Handler
	store  ConversationStore
	key    func(*Context) string
	mu     sync.Mutex
}

// NewConversation returns the conversation handler. Ends run in every state,
// which is where /cancel and similar exits belong.
func NewConversation(entry []Handler, states map[string][]Handler, ends []Handler, opts *ConversationOpts) *Conversation {
	c := &Conversation{entry: entry, states: states, ends: ends, store: NewMemoryStore()}
	if opts != nil {
		if opts.Store != nil {
			c.store = opts.Store
		}
		c.key = opts.Key
	}
	return c
}

func (c *Conversation) dialogKey(ctx *Context) string {
	if c.key != nil {
		return c.key(ctx)
	}
	return fmt.Sprintf("chat:%d:user:%d", ctx.ChatID(), ctx.FromID())
}

func firstMatch(hs []Handler, ctx *Context) Handler {
	for _, h := range hs {
		if h.Check(ctx) {
			return h
		}
	}
	return nil
}

// Name identifies the handler in logs and error reports.
func (c *Conversation) Name() string { return "conversation" }

// Check reports whether the dialog has something for this update.
func (c *Conversation) Check(ctx *Context) bool {
	state, active := c.store.Get(c.dialogKey(ctx))
	if !active {
		return firstMatch(c.entry, ctx) != nil
	}
	if firstMatch(c.ends, ctx) != nil {
		return true
	}
	return firstMatch(c.states[state], ctx) != nil
}

// Handle runs the matching handler and applies the state change it returns.
func (c *Conversation) Handle(gctx context.Context, u *Context) error {
	key := c.dialogKey(u)
	state, active := c.store.Get(key)
	if !active {
		h := firstMatch(c.entry, u)
		if h == nil {
			return ErrContinueGroups
		}
		return c.step(gctx, h, u, key)
	}
	if h := firstMatch(c.ends, u); h != nil {
		c.store.Delete(key)
		err := h.Handle(gctx, u)
		if errors.Is(err, ErrEndConversation) {
			return nil
		}
		return err
	}
	h := firstMatch(c.states[state], u)
	if h == nil {
		return ErrContinueGroups
	}
	return c.step(gctx, h, u, key)
}

func (c *Conversation) step(gctx context.Context, h Handler, u *Context, key string) error {
	err := h.Handle(gctx, u)
	var next *nextStateError
	switch {
	case errors.Is(err, ErrEndConversation):
		c.store.Delete(key)
		return nil
	case errors.As(err, &next):
		c.store.Set(key, next.name)
		return nil
	}
	return err
}

// State reports the dialog state for an update, for tests and for handlers that
// want to know where they are.
func (c *Conversation) State(ctx *Context) (string, bool) { return c.store.Get(c.dialogKey(ctx)) }

// SetState puts a dialog straight into a state.
func (c *Conversation) SetState(ctx *Context, state string) { c.store.Set(c.dialogKey(ctx), state) }

// Reset forgets a dialog.
func (c *Conversation) Reset(ctx *Context) { c.store.Delete(c.dialogKey(ctx)) }

// CommandName reports the command a message carries, without its arguments.
func CommandName(ctx *Context) string {
	if ctx.Message == nil {
		return ""
	}
	name, _, _ := ctx.Message.Command()
	return strings.ToLower(name)
}
