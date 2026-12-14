package ext

import (
	"context"
	"sort"
	"strings"
	"sync"
)

// Help collects what the bot's commands do and answers /help with the list.
// Commands added through Help.Command are registered and described in one go,
// so the help text cannot drift from the handlers.
type Help struct {
	mu    sync.Mutex
	title string
	order []string
	text  map[string]string
}

// NewHelp returns a help builder. The title is the first line of the answer.
func NewHelp(title string) *Help {
	return &Help{title: title, text: map[string]string{}}
}

// Add records one command and its description.
func (h *Help) Add(command, description string) {
	command = strings.TrimPrefix(strings.ToLower(command), "/")
	h.mu.Lock()
	if _, ok := h.text[command]; !ok {
		h.order = append(h.order, command)
	}
	h.text[command] = description
	h.mu.Unlock()
}

// Command registers a command handler and describes it in the help text.
func (h *Help) Command(command, description string, fn HandlerFunc) Handler {
	h.Add(command, description)
	return NewCommand(command, fn)
}

// Text renders the help answer, one line per command in the order they were added.
func (h *Help) Text() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var b strings.Builder
	if h.title != "" {
		b.WriteString(h.title)
		b.WriteString("\n")
	}
	for _, name := range h.order {
		b.WriteString("/")
		b.WriteString(name)
		if d := h.text[name]; d != "" {
			b.WriteString(" - ")
			b.WriteString(d)
		}
		b.WriteString("\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// Commands lists the recorded command names, sorted.
func (h *Help) Commands() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := append([]string(nil), h.order...)
	sort.Strings(out)
	return out
}

// Handler answers /help with the collected text.
func (h *Help) Handler() Handler {
	return NewCommand("help", func(ctx context.Context, c *Context) error {
		return c.Reply(ctx, h.Text())
	})
}

// StartPayload returns what follows /start, which is how deep links carry data
// (https://t.me/bot?start=payload).
func StartPayload(c *Context) string {
	if c == nil || c.Message == nil {
		return ""
	}
	name, args, ok := c.Message.Command()
	if !ok || name != "start" {
		return ""
	}
	return args
}
