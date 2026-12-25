package gogram

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"
)

// Message is an incoming or outgoing message delivered to handlers, and the
// result of SendMessage and EditMessage.
type Message struct {
	ID                int
	ChatID            int64 // Bot API style: users positive, groups negative, channels -100<id>
	OriginChatID      int64 // the chat this message itself lives in, when ChatID acts on another chat
	FromID            int64 // 0 when unknown (for example anonymous channel posts)
	Text              string
	Out               bool
	Post              bool // channel post
	Date              time.Time
	Entities          []MessageEntity
	ReplyToMessageID  int
	MediaType         string // "photo", "document", "video", "audio", "voice", "sticker", ... or ""
	Caption           string // the text that goes with media
	CaptionEntities   []MessageEntity
	ViaBotID          int64
	Forwarded         bool   // came from another chat
	ForwardedFromID   int64  // the chat it came from, 0 when hidden
	ForwardedFromName string // the name it came from, when the server gives one
	EditDate          time.Time
	ChatType          string  // "private", "group", "supergroup" or "channel"
	Service           bool    // a service message (join, pin, title change, ...)
	Action            string  // service action constructor, e.g. "messageActionChatAddUser"
	ActionUsers       []any   // user ids carried by the action, when any
	Raw               *Object // the underlying TL object (message, updateShortMessage, ...)

	client *Client
}

// Reply sends text back to the same chat as a reply to this message.
func (m *Message) Reply(ctx context.Context, text string, opts ...SendOption) (*Message, error) {
	chat := m.ChatID
	if m.OriginChatID != 0 {
		chat = m.OriginChatID
	}
	return m.client.SendMessage(ctx, chat, text, append([]SendOption{ReplyTo(m.ID)}, opts...)...)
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

// CallbackQuery is a button press on an inline keyboard.
type CallbackQuery struct {
	ID            int64
	FromID        int64
	ChatID        int64 // 0 for inline messages
	MessageID     int   // 0 for inline messages
	Data          []byte
	GameShortName string
	Inline        bool
	Raw           *Object

	client *Client
}

// Answer acknowledges the query, optionally showing text or an alert box.
func (q *CallbackQuery) Answer(ctx context.Context, text string, alert bool) error {
	req := TL("messages.setBotCallbackAnswer", "query_id", q.ID, "cache_time", 0)
	if text != "" {
		if q.ChatID != 0 {
			text = q.client.localizeText(q.ChatID, text)
		}
		req.Fields["message"] = text
	}
	if alert {
		req.Fields["alert"] = true
	}
	_, err := q.client.Invoke(ctx, req)
	return err
}

// OnMessage registers a handler for new messages that pass every filter.
// Handlers run in their own goroutines.
func (c *Client) OnMessage(h func(context.Context, *Message), filters ...Filter) {
	c.cmu.Lock()
	c.handlers = append(c.handlers, msgHandler{h, filters})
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

// OnCallbackQuery registers a handler for inline keyboard button presses.
// When dataPrefix is non-empty, only queries whose data starts with it match.
func (c *Client) OnCallbackQuery(h func(context.Context, *CallbackQuery), dataPrefix ...string) {
	c.cmu.Lock()
	c.cbHandlers = append(c.cbHandlers, cbHandler{h, dataPrefix})
	c.cmu.Unlock()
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

var mediaKind = map[string]string{
	"messageMediaPhoto": "photo", "messageMediaDocument": "document",
	"messageMediaGeo": "location", "messageMediaContact": "contact",
	"messageMediaPoll": "poll", "messageMediaVenue": "venue",
	"messageMediaDice": "dice", "messageMediaStory": "story",
	"messageMediaGiveaway": "giveaway", "messageMediaInvoice": "invoice",
	"messageMediaWebPage": "web_page",
}

var docType = map[string]string{
	"video": "video", "audio": "audio", "voice": "voice",
	"roundvideo": "video_note", "sticker": "sticker", "gif": "animation",
}

func mediaTypeOf(m *Object) string {
	md := m.Obj("media")
	if md == nil {
		return ""
	}
	kind := mediaKind[md.Name]
	if kind == "document" {
		if doc := md.Obj("document"); doc != nil {
			for _, a := range doc.List("attributes") {
				if ao, ok := a.(*Object); ok {
					switch ao.Name {
					case "documentAttributeVideo":
						if ao.Bool("round_message") {
							return "video_note"
						}
						return "video"
					case "documentAttributeAudio":
						if ao.Bool("voice") {
							return "voice"
						}
						return "audio"
					case "documentAttributeSticker":
						return "sticker"
					case "documentAttributeAnimated":
						return "animation"
					}
				}
			}
		}
		return "document"
	}
	if kind == "" && md.Name != "messageMediaEmpty" {
		return strings.TrimPrefix(md.Name, "messageMedia")
	}
	return kind
}

// messageFrom builds a Message from a full "message" TL object.
func (c *Client) messageFrom(m *Object) *Message {
	msg := &Message{
		ID: int(m.Int("id")), ChatID: peerToChatID(m.Obj("peer_id")),
		Text: m.Str("message"), Out: m.Bool("out"), Post: m.Bool("post"),
		Date: time.Unix(m.Int("date"), 0), Entities: entitiesFromObjects(m.List("entities")),
		MediaType: mediaTypeOf(m), ViaBotID: m.Int("via_bot_id"), Raw: m, client: c,
	}
	if act := m.Obj("action"); act != nil {
		msg.Service = true
		msg.Action = act.Name
		msg.ActionUsers = act.List("users")
	}
	from := peerToChatID(m.Obj("from_id"))
	if from == 0 && !msg.Post {
		from = msg.ChatID
	}
	msg.FromID = from
	msg.ReplyToMessageID = replyToID(m)
	if msg.MediaType != "" && msg.Text != "" {
		msg.Caption = msg.Text
		msg.CaptionEntities = msg.Entities
	}
	if fwd := m.Obj("fwd_from"); fwd != nil {
		msg.Forwarded = true
		msg.ForwardedFromID = peerToChatID(fwd.Obj("from_id"))
		msg.ForwardedFromName = fwd.Str("from_name")
	}
	if ed := m.Int("edit_date"); ed != 0 {
		msg.EditDate = time.Unix(ed, 0)
	}
	msg.ChatType = chatTypeOf(msg.ChatID, msg.Post)
	return msg
}

// chatTypeOf names the chat kind the way the Bot API does.
func chatTypeOf(chatID int64, post bool) string {
	switch {
	case post:
		return "channel"
	case chatID > 0:
		return "private"
	case chatID <= channelBase:
		return "supergroup"
	}
	return "group"
}

// replyToID reads the id of the message a message or short update replies to.
// It is a flags.4 field on messageReplyHeader, so it can be absent.
func replyToID(o *Object) int {
	if rt := o.Obj("reply_to"); rt != nil {
		return int(rt.Int("reply_to_msg_id"))
	}
	return 0
}

// toMessages turns an update into messages. The short forms carry their reply
// header on the update itself: without reading it, a command sent as a reply
// looks like a command sent on its own.
func (c *Client) toMessages(o *Object) []*Message {
	switch o.Name {
	case "updateShortMessage":
		from := o.Int("user_id")
		if o.Bool("out") {
			from = c.selfID
		}
		return []*Message{{ID: int(o.Int("id")), ChatID: o.Int("user_id"), FromID: from, Text: o.Str("message"),
			Out: o.Bool("out"), Date: time.Unix(o.Int("date"), 0), Entities: entitiesFromObjects(o.List("entities")),
			ChatType: "private", ReplyToMessageID: replyToID(o), Raw: o, client: c}}
	case "updateShortChatMessage":
		return []*Message{{ID: int(o.Int("id")), ChatID: -o.Int("chat_id"), FromID: o.Int("from_id"), Text: o.Str("message"),
			Out: o.Bool("out"), Date: time.Unix(o.Int("date"), 0), Entities: entitiesFromObjects(o.List("entities")),
			ChatType: "group", ReplyToMessageID: replyToID(o), Raw: o, client: c}}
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
	case "updateNewMessage", "updateNewChannelMessage", "updateShortSentMessage":
		m := o.Obj("message")
		if m == nil || (m.Name != "message" && m.Name != "messageService") {
			return nil
		}
		return []*Message{c.messageFrom(m)}
	}
	return nil
}

func (c *Client) toCallback(o *Object) *CallbackQuery {
	switch o.Name {
	case "updateBotCallbackQuery":
		return &CallbackQuery{ID: o.Int("query_id"), FromID: o.Int("user_id"),
			ChatID: peerToChatID(o.Obj("peer")), MessageID: int(o.Int("msg_id")),
			Data: bytesOf(o.Get("data")), GameShortName: o.Str("game_short_name"), Raw: o, client: c}
	case "updateInlineBotCallbackQuery":
		return &CallbackQuery{ID: o.Int("query_id"), FromID: o.Int("user_id"), Inline: true,
			Data: bytesOf(o.Get("data")), GameShortName: o.Str("game_short_name"), Raw: o, client: c}
	case "updates", "updatesCombined", "updateShort":
		var inner []*Object
		if o.Name == "updateShort" {
			inner = []*Object{o.Obj("update")}
		} else {
			for _, u := range o.List("updates") {
				if uo, ok := u.(*Object); ok {
					inner = append(inner, uo)
				}
			}
		}
		for _, u := range inner {
			if q := c.toCallback(u); q != nil {
				return q
			}
		}
	}
	return nil
}

func bytesOf(v any) []byte {
	switch x := v.(type) {
	case []byte:
		return x
	case string:
		return []byte(x)
	}
	return nil
}

func (c *Client) dispatch(ctx context.Context, o *Object) {
	c.cache(o)
	c.dispatchExtras(ctx, o)
	for _, su := range secretUpdates(o) {
		go c.handleSecretUpdate(ctx, su)
	}
	c.cmu.Lock()
	hs := append([]msgHandler(nil), c.handlers...)
	cbs := append([]cbHandler(nil), c.cbHandlers...)
	c.cmu.Unlock()
	if q := c.toCallback(o); q != nil {
		for _, h := range cbs {
			if len(h.prefix) > 0 {
				ok := false
				for _, p := range h.prefix {
					if strings.HasPrefix(string(q.Data), p) {
						ok = true
						break
					}
				}
				if !ok {
					continue
				}
			}
			go func(h cbHandler) {
				defer func() {
					if r := recover(); r != nil {
						fmt.Fprintf(os.Stderr, "gogram: callback handler panic: %v\n", r)
					}
				}()
				h.h(ctx, q)
			}(h)
		}
	}
	for _, m := range c.toMessages(o) {
		for _, h := range hs {
			pass := true
			for _, f := range h.filters {
				if f != nil && !f(m) {
					pass = false
					break
				}
			}
			if !pass {
				continue
			}
			go func(h msgHandler, m *Message) {
				defer func() {
					if r := recover(); r != nil {
						fmt.Fprintf(os.Stderr, "gogram: handler panic: %v\n", r)
					}
				}()
				h.h(ctx, m)
			}(h, m)
		}
	}
}

// StartPayload returns the argument of /start, which is how a deep link carries
// data: https://t.me/bot?start=payload arrives as "/start payload".
func (m *Message) StartPayload() string {
	name, args, ok := m.Command()
	if !ok || name != "start" {
		return ""
	}
	return args
}
