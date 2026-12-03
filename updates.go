package gogram

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"
)

// Message is an incoming or outgoing text message delivered to handlers.
type Message struct {
	ID     int
	ChatID int64 // Bot API style: users positive, groups negative, channels -100<id>
	FromID int64 // 0 when unknown (for example channel posts)
	Text   string
	Out    bool
	Date   time.Time
	Raw    *Object // the underlying TL object (message, updateShortMessage, ...)

	client *Client
}

// Reply sends text back to the same chat as a reply to this message.
func (m *Message) Reply(ctx context.Context, text string, opts ...SendOption) (*Object, error) {
	return m.client.SendMessage(ctx, m.ChatID, text, append([]SendOption{ReplyTo(m.ID)}, opts...)...)
}

// Command returns the command name and its arguments when the text starts with "/".
// "/start@mybot hello" gives ("start", "hello").
func (m *Message) Command() (name, args string, ok bool) {
	if !strings.HasPrefix(m.Text, "/") {
		return "", "", false
	}
	first, rest, _ := strings.Cut(m.Text[1:], " ")
	first, _, _ = strings.Cut(first, "@")
	return strings.ToLower(first), strings.TrimSpace(rest), first != ""
}

// OnMessage registers a handler for every new message. Handlers run in their own goroutines.
func (c *Client) OnMessage(h func(context.Context, *Message)) {
	c.cmu.Lock()
	c.handlers = append(c.handlers, h)
	c.cmu.Unlock()
}

// OnCommand registers a handler for "/name" messages.
func (c *Client) OnCommand(name string, h func(ctx context.Context, m *Message, args string)) {
	name = strings.ToLower(strings.TrimPrefix(name, "/"))
	c.OnMessage(func(ctx context.Context, m *Message) {
		if n, a, ok := m.Command(); ok && n == name {
			h(ctx, m, a)
		}
	})
}

func peerToChatID(p *Object) int64 {
	if p == nil {
		return 0
	}
	switch p.Name {
	case "peerUser":
		return p.Int("user_id")
	case "peerChat":
		return -p.Int("chat_id")
	case "peerChannel":
		return channelBase - p.Int("channel_id")
	}
	return 0
}

func (c *Client) toMessages(o *Object) []*Message {
	switch o.Name {
	case "updateShortMessage":
		from := o.Int("user_id")
		if o.Bool("out") {
			from = c.selfID
		}
		return []*Message{{ID: int(o.Int("id")), ChatID: o.Int("user_id"), FromID: from, Text: o.Str("message"),
			Out: o.Bool("out"), Date: time.Unix(o.Int("date"), 0), Raw: o, client: c}}
	case "updateShortChatMessage":
		return []*Message{{ID: int(o.Int("id")), ChatID: -o.Int("chat_id"), FromID: o.Int("from_id"), Text: o.Str("message"),
			Out: o.Bool("out"), Date: time.Unix(o.Int("date"), 0), Raw: o, client: c}}
	case "updateShort":
		if u := o.Obj("update"); u != nil {
			return c.toMessages(u)
		}
	case "updates", "updatesCombined":
		c.cache(o.List("users"))
		c.cache(o.List("chats"))
		var out []*Message
		for _, u := range o.List("updates") {
			if uo, ok := u.(*Object); ok {
				out = append(out, c.toMessages(uo)...)
			}
		}
		return out
	case "updateNewMessage", "updateNewChannelMessage":
		m := o.Obj("message")
		if m == nil || m.Name != "message" {
			return nil
		}
		from := peerToChatID(m.Obj("from_id"))
		if from == 0 && !m.Bool("post") {
			from = peerToChatID(m.Obj("peer_id"))
		}
		return []*Message{{ID: int(m.Int("id")), ChatID: peerToChatID(m.Obj("peer_id")), FromID: from, Text: m.Str("message"),
			Out: m.Bool("out"), Date: time.Unix(m.Int("date"), 0), Raw: m, client: c}}
	}
	return nil
}

func (c *Client) dispatch(ctx context.Context, o *Object) {
	c.cache(o)
	msgs := c.toMessages(o)
	c.cmu.Lock()
	hs := make([]func(context.Context, *Message), len(c.handlers))
	copy(hs, c.handlers)
	c.cmu.Unlock()
	for _, m := range msgs {
		for _, h := range hs {
			go func(h func(context.Context, *Message), m *Message) {
				defer func() {
					if r := recover(); r != nil {
						fmt.Fprintf(os.Stderr, "gogram: handler panic: %v\n", r)
					}
				}()
				h(ctx, m)
			}(h, m)
		}
	}
}

// Run receives updates and calls the registered handlers until ctx ends or the connection drops.
// It also keeps the connection alive with a ping every minute.
func (c *Client) Run(ctx context.Context) error {
	c.mu.Lock()
	s := c.sess
	c.mu.Unlock()
	if s == nil {
		return fmt.Errorf("gogram: not connected")
	}
	if _, err := c.Invoke(ctx, TL("updates.getState")); err != nil {
		return err
	}
	c.mu.Lock()
	s = c.sess
	c.mu.Unlock()
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-s.Done():
			return s.Err()
		case u := <-s.Updates:
			c.dispatch(ctx, u)
		case <-tick.C:
			pctx, cancel := context.WithTimeout(ctx, 20*time.Second)
			_, err := s.Ping(pctx)
			cancel()
			if err != nil {
				return err
			}
		}
	}
}
