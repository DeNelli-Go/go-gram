package gogram

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"time"
)

// SendOption adjusts a sent or edited message.
type SendOption func(*sendOpts)

type sendOpts struct {
	replyTo    int
	silent     bool
	noWebpage  bool
	protect    bool
	markup     *Object
	parseMode  string
	scheduleAt int32
}

// ReplyTo makes the message a reply to message id.
func ReplyTo(id int) SendOption {
	return func(o *sendOpts) { o.replyTo = id }
}

// Silent sends without a notification sound.
func Silent() SendOption { return func(o *sendOpts) { o.silent = true } }

// DisablePreview suppresses the link preview.
func DisablePreview() SendOption { return func(o *sendOpts) { o.noWebpage = true } }

// ProtectContent blocks forwarding and saving by recipients.
func ProtectContent() SendOption { return func(o *sendOpts) { o.protect = true } }

// Markup attaches a reply markup built with this package's keyboard helpers,
// or any raw reply_markup TL object.
func Markup(m *Object) SendOption { return func(o *sendOpts) { o.markup = m } }

// Parse overrides Config.ParseMode for this message ("html" or "markdown").
func Parse(mode string) SendOption { return func(o *sendOpts) { o.parseMode = mode } }

// ScheduleAt schedules the message for a Unix timestamp.
func ScheduleAt(ts int64) SendOption { return func(o *sendOpts) { o.scheduleAt = int32(ts) } }

func (c *Client) applySendOpts(req *Object, peer any, text string, opts []SendOption) error {
	so := sendOpts{parseMode: c.cfg.ParseMode}
	for _, o := range opts {
		o(&so)
	}
	text = c.localizeText(peer, text)
	c.localizeMarkup(peer, so.markup)
	mode := so.parseMode
	plain, ents, err := parseText(text, mode)
	if err != nil {
		return fmt.Errorf("gogram: parse %s: %w", mode, err)
	}
	req.Fields["message"] = plain
	if len(ents) > 0 {
		v := make([]any, len(ents))
		for i, e := range ents {
			v[i] = e
		}
		req.Fields["entities"] = v
	}
	if so.replyTo != 0 {
		req.Fields["reply_to"] = TL("inputReplyToMessage", "reply_to_msg_id", so.replyTo)
	}
	if so.silent {
		req.Fields["silent"] = true
	}
	if so.noWebpage {
		req.Fields["no_webpage"] = true
	}
	if so.protect {
		req.Fields["noforwards"] = true
	}
	if so.markup != nil {
		req.Fields["reply_markup"] = so.markup
	}
	if so.scheduleAt != 0 {
		req.Fields["schedule_date"] = so.scheduleAt
	}
	return nil
}

func (c *Client) firstMessage(v any, err error) (*Message, error) {
	if err != nil {
		return nil, err
	}
	o, _ := v.(*Object)
	if o == nil {
		return nil, errors.New("gogram: unexpected result, not an object")
	}
	c.cache(v)
	if ms := c.toMessages(o); len(ms) > 0 {
		return ms[0], nil
	}
	// updateShortSentMessage and friends: no full message echoed back
	if o.Name == "updateShortSentMessage" {
		return &Message{ID: int(o.Int("id")), Out: true, Text: o.Str("message"),
			Date:     time.Unix(o.Int("date"), 0),
			Entities: entitiesFromObjects(o.List("entities")), Raw: o, client: c}, nil
	}
	return nil, nil
}

// SendMessage sends text to a peer: a user/chat/channel id, "me", or "@username".
// The text is formatted with Config.ParseMode or the Parse option.
func (c *Client) SendMessage(ctx context.Context, peer any, text string, opts ...SendOption) (*Message, error) {
	ip, err := c.inputPeer(ctx, peer)
	if err != nil {
		return nil, err
	}
	rid := int64(binary.LittleEndian.Uint64(randBytes(8)))
	req := TL("messages.sendMessage", "peer", ip, "random_id", rid)
	if err := c.applySendOpts(req, peer, text, opts); err != nil {
		return nil, err
	}
	return c.firstMessage(c.Invoke(ctx, req))
}

// EditMessage edits the text of one of the account's own messages.
func (c *Client) EditMessage(ctx context.Context, peer any, id int, text string, opts ...SendOption) (*Message, error) {
	ip, err := c.inputPeer(ctx, peer)
	if err != nil {
		return nil, err
	}
	req := TL("messages.editMessage", "peer", ip, "id", id)
	if err := c.applySendOpts(req, peer, text, opts); err != nil {
		return nil, err
	}
	return c.firstMessage(c.Invoke(ctx, req))
}

// DeleteMessages deletes messages by id, revoking them for everyone where possible.
// It returns the number of messages the server counted as deleted.
func (c *Client) DeleteMessages(ctx context.Context, peer any, ids ...int) (int, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	v := make([]any, len(ids))
	for i, id := range ids {
		v[i] = id
	}
	var res any
	var err error
	if id, ok := peer.(int64); ok && id <= channelBase {
		ic, e := c.inputChannel(ctx, peer)
		if e != nil {
			return 0, e
		}
		res, err = c.Invoke(ctx, TL("channels.deleteMessages", "channel", ic, "id", v))
	} else if id2, ok2 := peer.(int); ok2 && int64(id2) <= channelBase {
		ic, e := c.inputChannel(ctx, peer)
		if e != nil {
			return 0, e
		}
		res, err = c.Invoke(ctx, TL("channels.deleteMessages", "channel", ic, "id", v))
	} else {
		res, err = c.Invoke(ctx, TL("messages.deleteMessages", "id", v, "revoke", true))
	}
	if err != nil {
		return 0, err
	}
	if o, ok := res.(*Object); ok {
		return int(o.Int("affected_count")), nil
	}
	return 0, nil
}

// ForwardMessages forwards messages between peers without quoting.
func (c *Client) ForwardMessages(ctx context.Context, to, from any, ids ...int) error {
	if len(ids) == 0 {
		return nil
	}
	it, err := c.inputPeer(ctx, to)
	if err != nil {
		return err
	}
	ifr, err := c.inputPeer(ctx, from)
	if err != nil {
		return err
	}
	v := make([]any, len(ids))
	rids := make([]any, len(ids))
	for i, id := range ids {
		v[i] = id
		rids[i] = int64(binary.LittleEndian.Uint64(randBytes(8)))
	}
	_, err = c.Invoke(ctx, TL("messages.forwardMessages",
		"from_peer", ifr, "to_peer", it, "id", v, "random_id", rids))
	return err
}

// GetMe returns the logged-in account.
func (c *Client) GetMe(ctx context.Context) (*User, error) {
	v, err := c.Invoke(ctx, TL("users.getUsers", "id", []any{TL("inputUserSelf")}))
	if err != nil {
		return nil, err
	}
	l, _ := v.([]any)
	if len(l) == 0 {
		return nil, errors.New("gogram: empty getUsers answer")
	}
	u := userFromObject(l[0].(*Object))
	if u == nil {
		return nil, errors.New("gogram: getUsers did not return a user")
	}
	return u, nil
}

// GetUser fetches a user's profile. The peer must resolve to a user
// (id, "@username" or "me").
func (c *Client) GetUser(ctx context.Context, peer any) (*User, error) {
	iu, err := c.inputUser(ctx, peer)
	if err != nil {
		return nil, err
	}
	v, err := c.Invoke(ctx, TL("users.getFullUser", "id", iu))
	if err != nil {
		return nil, err
	}
	o, _ := v.(*Object)
	c.cache(o)
	for _, x := range o.List("users") {
		if u := userFromObject(x.(*Object)); u != nil {
			return u, nil
		}
	}
	return nil, errors.New("gogram: no user in getFullUser answer")
}

// GetChat fetches a group, supergroup or channel. For users, use GetUser.
func (c *Client) GetChat(ctx context.Context, peer any) (*Chat, error) {
	id, ok := toInt64(peer)
	if !ok {
		ip, err := c.inputPeer(ctx, peer)
		if err != nil {
			return nil, err
		}
		switch ip.Name {
		case "inputPeerChat":
			id = -ip.Int("chat_id")
		case "inputPeerChannel":
			id = channelBase - ip.Int("channel_id")
		default:
			return nil, errors.New("gogram: GetChat needs a group or channel, got a user peer")
		}
	}
	var req *Object
	if id <= channelBase {
		ic, err := c.inputChannel(ctx, id)
		if err != nil {
			return nil, err
		}
		req = TL("channels.getFullChannel", "channel", ic)
	} else if id < 0 {
		req = TL("messages.getFullChat", "chat_id", -id)
	} else {
		return nil, errors.New("gogram: GetChat needs a group or channel, got a user id")
	}
	v, err := c.Invoke(ctx, req)
	if err != nil {
		return nil, err
	}
	o, _ := v.(*Object)
	c.cache(o)
	for _, x := range o.List("chats") {
		if ch := chatFromObject(x.(*Object)); ch != nil {
			if fc := o.Obj("full_chat"); fc != nil {
				ch.About = fc.Str("about")
				if n := int(fc.Int("participants_count")); n > 0 {
					ch.MembersCount = n
				}
			}
			return ch, nil
		}
	}
	return nil, errors.New("gogram: no chat in answer")
}

// inputUser resolves peer to an inputUser TL object.
func (c *Client) inputUser(ctx context.Context, peer any) (*Object, error) {
	ip, err := c.inputPeer(ctx, peer)
	if err != nil {
		return nil, err
	}
	switch ip.Name {
	case "inputPeerSelf":
		return TL("inputUserSelf"), nil
	case "inputPeerUser", "inputPeerUserFromMessage":
		return TL("inputUser", "user_id", ip.Int("user_id"), "access_hash", ip.Int("access_hash")), nil
	}
	return nil, fmt.Errorf("gogram: peer %s is not a user", ip.Name)
}

// inputChannel resolves peer to an inputChannel TL object.
func (c *Client) inputChannel(ctx context.Context, peer any) (*Object, error) {
	ip, err := c.inputPeer(ctx, peer)
	if err != nil {
		return nil, err
	}
	if ip.Name == "inputPeerChannel" {
		return TL("inputChannel", "channel_id", ip.Int("channel_id"), "access_hash", ip.Int("access_hash")), nil
	}
	return nil, fmt.Errorf("gogram: peer %s is not a channel", ip.Name)
}

// SetLocalizer installs a function that rewrites outgoing message text, media
// captions and inline button labels for a chat. It receives the chat id and the
// text and returns the text to send. Nil turns localization off.
func (c *Client) SetLocalizer(f func(chat int64, text string) string) {
	c.cmu.Lock()
	c.localizer = f
	c.cmu.Unlock()
}

func (c *Client) localizeFor(peer any) func(string) string {
	id, ok := peer.(int64)
	if !ok {
		return nil
	}
	c.cmu.Lock()
	f := c.localizer
	c.cmu.Unlock()
	if f == nil {
		return nil
	}
	return func(s string) string { return f(id, s) }
}

func (c *Client) localizeText(peer any, text string) string {
	if f := c.localizeFor(peer); f != nil && text != "" {
		return f(text)
	}
	return text
}

// localizeMarkup rewrites the label of every button in an inline keyboard.
func (c *Client) localizeMarkup(peer any, markup *Object) {
	f := c.localizeFor(peer)
	if f == nil || markup == nil {
		return
	}
	rows, _ := markup.Fields["rows"].([]any)
	for _, r := range rows {
		ro, ok := r.(*Object)
		if !ok {
			continue
		}
		btns, _ := ro.Fields["buttons"].([]any)
		for _, b := range btns {
			if bo, ok := b.(*Object); ok {
				if t, ok := bo.Fields["text"].(string); ok && t != "" {
					bo.Fields["text"] = f(t)
				}
			}
		}
	}
}
