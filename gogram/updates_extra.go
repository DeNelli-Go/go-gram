package gogram

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"time"
)

// extraHandlers holds the registrations for the update kinds that are not
// messages or callback queries.
type extraHandlers struct {
	inlineQuery  []func(context.Context, *InlineQuery)
	chosenInline []func(context.Context, *ChosenInlineResult)
	poll         []func(context.Context, *Poll)
	pollAnswer   []func(context.Context, *PollAnswer)
	chatMember   []func(context.Context, *ChatMemberUpdated)
	joinRequest  []func(context.Context, *ChatJoinRequest)
	reaction     []func(context.Context, *MessageReaction)
	shipping     []func(context.Context, *ShippingQuery)
	preCheckout  []func(context.Context, *PreCheckoutQuery)
	business     []func(context.Context, *BusinessConnection)
}

// The update types below are the ones gotgbot exposes as their own handler
// kinds. They arrive as their own TL updates, so each one gets a typed value
// and its own registration method.

// InlineQuery is a user typing in a bot's inline mode.
type InlineQuery struct {
	ID       int64
	FromID   int64
	Query    string
	Offset   string
	ChatType string // "private", "group", "supergroup", "channel", or "" when the server does not say
	Raw      *Object

	client *Client
}

// InlineResult is one result offered for an inline query.
type InlineResult struct {
	ID          string
	Type        string // "article", "photo", "gif", "video", "audio", "voice", "document", ...
	Title       string
	Description string
	URL         string
	Text        string // the message sent when the user picks this result
	NoWebpage   bool
}

// Answer offers results to the user who typed the query.
func (q *InlineQuery) Answer(ctx context.Context, results []InlineResult) error {
	return q.AnswerPage(ctx, results, 0, "")
}

// AnswerPage answers with a cache time and the offset of the next page.
func (q *InlineQuery) AnswerPage(ctx context.Context, results []InlineResult, cacheTime int, nextOffset string) error {
	items := make([]any, len(results))
	for i, r := range results {
		items[i] = r.object()
	}
	req := TL("messages.setInlineBotResults", "query_id", q.ID, "results", items, "cache_time", int64(cacheTime))
	if nextOffset != "" {
		req.Fields["next_offset"] = nextOffset
	}
	_, err := q.client.Invoke(ctx, req)
	return err
}

func (r InlineResult) object() *Object {
	typ := r.Type
	if typ == "" {
		typ = "article"
	}
	id := r.ID
	if id == "" {
		id = "1"
	}
	text := r.Text
	if text == "" {
		text = r.Title
	}
	msg := TL("inputBotInlineMessageText", "message", text)
	if r.NoWebpage {
		msg.Fields["no_webpage"] = true
	}
	o := TL("inputBotInlineResult", "id", id, "type", typ, "send_message", msg)
	if r.Title != "" {
		o.Fields["title"] = r.Title
	}
	if r.Description != "" {
		o.Fields["description"] = r.Description
	}
	if r.URL != "" {
		o.Fields["url"] = r.URL
	}
	return o
}

// ChosenInlineResult is the result a user picked from a bot's inline results.
type ChosenInlineResult struct {
	ResultID        string
	FromID          int64
	Query           string
	InlineMessageID *Object // inputBotInlineMessageID of the sent message, nil when unknown
	Raw             *Object
}

// Poll is a poll the bot can see, with its current results.
type Poll struct {
	ID          int64
	ChatID      int64
	MessageID   int
	Question    string
	Options     []PollOption
	TotalVoters int
	Closed      bool
	Quiz        bool
	Solution    string
	Raw         *Object
}

// PollOption is one answer of a poll and how many people picked it.
type PollOption struct {
	Text   string
	Voters int
}

// PollAnswer is one person voting in a poll. Options holds the poll's answer
// identifiers, the same bytes the poll carries for each answer.
type PollAnswer struct {
	PollID  int64
	FromID  int64
	Options [][]byte
	Raw     *Object
}

// ChatMemberUpdated is a change to one member of a chat the bot is in.
type ChatMemberUpdated struct {
	ChatID    int64
	FromID    int64 // who made the change
	UserID    int64 // whose membership changed
	Date      time.Time
	OldStatus string
	NewStatus string
	Mine      bool // the bot's own membership changed
	Raw       *Object
}

// ChatJoinRequest is someone asking to join a chat through an invite link.
type ChatJoinRequest struct {
	ChatID     int64
	FromID     int64
	Date       time.Time
	About      string
	InviteLink string
	Raw        *Object
}

// MessageReaction is a reaction added to or removed from a message.
type MessageReaction struct {
	ChatID    int64
	MessageID int
	FromID    int64
	Date      time.Time
	Old       []string
	New       []string
	Raw       *Object
}

// ShippingAddress is the address a shipping query carries.
type ShippingAddress struct {
	Country  string
	State    string
	City     string
	Line1    string
	Line2    string
	Postcode string
}

// ShippingOption is one delivery choice offered to a buyer.
type ShippingOption struct {
	ID    string
	Title string
	Price int64 // in the smallest unit of the invoice currency
}

func (o ShippingOption) object() *Object {
	return TL("shippingOption", "id", o.ID, "title", o.Title,
		"prices", []any{TL("labeledPrice", "label", o.Title, "amount", o.Price)})
}

// ShippingQuery asks the bot for shipping options before payment.
type ShippingQuery struct {
	ID      int64
	FromID  int64
	Payload string
	Address ShippingAddress
	Raw     *Object

	client *Client
}

// Answer replies with shipping options, or with an empty list for no shipping.
func (q *ShippingQuery) Answer(ctx context.Context, options []ShippingOption) error {
	items := make([]any, len(options))
	for i, o := range options {
		items[i] = o.object()
	}
	req := TL("messages.setBotShippingResults", "query_id", q.ID, "shipping_options", items)
	_, err := q.client.Invoke(ctx, req)
	return err
}

// AnswerError stops the order with a message shown to the buyer.
func (q *ShippingQuery) AnswerError(ctx context.Context, reason string) error {
	req := TL("messages.setBotShippingResults", "query_id", q.ID, "error", reason)
	_, err := q.client.Invoke(ctx, req)
	return err
}

// PreCheckoutQuery is the last step before a payment is taken.
type PreCheckoutQuery struct {
	ID               int64
	FromID           int64
	Payload          string
	Currency         string
	TotalAmount      int64
	ShippingOptionID string
	Raw              *Object

	client *Client
}

// Answer approves or rejects the payment.
func (q *PreCheckoutQuery) Answer(ctx context.Context, ok bool, reason string) error {
	req := TL("messages.setBotPrecheckoutResults", "query_id", q.ID)
	if ok {
		req.Fields["success"] = true
	} else if reason != "" {
		req.Fields["error"] = reason
	}
	_, err := q.client.Invoke(ctx, req)
	return err
}

// BusinessConnection is a user connecting the bot to their business account.
type BusinessConnection struct {
	ID      string
	UserID  int64
	DCID    int
	Date    time.Time
	Enabled bool
	Raw     *Object
}

func peerChatType(p *Object) string {
	if p == nil {
		return ""
	}
	switch p.Name {
	case "inlineQueryPeerTypeSameBotPM", "inlineQueryPeerTypeBotPM", "inlineQueryPeerTypePM":
		return "private"
	case "inlineQueryPeerTypeChat", "inlineQueryPeerTypeMegagroup":
		return "group"
	case "inlineQueryPeerTypeBroadcast":
		return "channel"
	}
	return ""
}

func inlineQueryFrom(o *Object, c *Client) *InlineQuery {
	if o == nil || o.Name != "updateBotInlineQuery" {
		return nil
	}
	return &InlineQuery{
		ID:       o.Int("query_id"),
		FromID:   o.Int("user_id"),
		Query:    o.Str("query"),
		Offset:   o.Str("offset"),
		ChatType: peerChatType(o.Obj("peer_type")),
		Raw:      o,
		client:   c,
	}
}

func chosenInlineResultFrom(o *Object) *ChosenInlineResult {
	if o == nil || o.Name != "updateBotInlineSend" {
		return nil
	}
	return &ChosenInlineResult{
		ResultID:        o.Str("id"),
		FromID:          o.Int("user_id"),
		Query:           o.Str("query"),
		InlineMessageID: o.Obj("msg_id"),
		Raw:             o,
	}
}

func pollFrom(o *Object) *Poll {
	if o == nil || o.Name != "updateMessagePoll" {
		return nil
	}
	p := &Poll{ID: o.Int("poll_id"), Raw: o}
	if peer := o.Obj("peer"); peer != nil {
		p.ChatID = peerToChatID(peer)
	}
	p.MessageID = int(o.Int("msg_id"))
	answers := o.Obj("poll")
	if answers != nil {
		p.Question = answers.Str("question")
		p.Closed = answers.Bool("closed")
		p.Quiz = answers.Bool("quiz")
		for _, a := range answers.List("answers") {
			ao, ok := a.(*Object)
			if !ok {
				continue
			}
			p.Options = append(p.Options, PollOption{Text: ao.Str("text")})
		}
	}
	if res := o.Obj("results"); res != nil {
		p.TotalVoters = int(res.Int("total_voters"))
		p.Solution = res.Str("solution")
		votes := map[string]int{}
		for _, v := range res.List("results") {
			vo, ok := v.(*Object)
			if !ok {
				continue
			}
			votes[string(bytesOf(vo.Get("option")))] = int(vo.Int("voters"))
		}
		if answers != nil {
			for i, a := range answers.List("answers") {
				ao, ok := a.(*Object)
				if !ok || i >= len(p.Options) {
					continue
				}
				p.Options[i].Voters = votes[string(bytesOf(ao.Get("option")))]
			}
		}
	}
	return p
}

func pollAnswerFrom(o *Object) *PollAnswer {
	if o == nil || o.Name != "updateMessagePollVote" {
		return nil
	}
	a := &PollAnswer{PollID: o.Int("poll_id"), Raw: o}
	if peer := o.Obj("peer"); peer != nil {
		a.FromID = peerToChatID(peer)
	}
	for _, v := range o.List("options") {
		a.Options = append(a.Options, bytesOf(v))
	}
	return a
}

func participantStatus(p *Object) string {
	if p == nil {
		return "left"
	}
	switch p.Name {
	case "chatParticipantCreator", "channelParticipantCreator":
		return "creator"
	case "chatParticipantAdmin", "channelParticipantAdmin":
		return "administrator"
	case "chatParticipant", "channelParticipant", "channelParticipantSelf":
		return "member"
	case "channelParticipantLeft":
		return "left"
	case "chatParticipantBanned", "channelParticipantBanned":
		if p.Bool("left") {
			return "kicked"
		}
		return "restricted"
	}
	return "member"
}

func chatMemberFrom(o *Object, c *Client) *ChatMemberUpdated {
	if o == nil {
		return nil
	}
	m := &ChatMemberUpdated{Raw: o, Date: time.Unix(o.Int("date"), 0)}
	switch o.Name {
	case "updateChatParticipant":
		m.ChatID = -o.Int("chat_id")
	case "updateChannelParticipant":
		m.ChatID = channelBase - o.Int("channel_id")
	default:
		return nil
	}
	m.FromID = o.Int("actor_id")
	m.UserID = o.Int("user_id")
	m.OldStatus = participantStatus(o.Obj("prev_participant"))
	m.NewStatus = participantStatus(o.Obj("new_participant"))
	if c != nil && c.selfID != 0 && m.UserID == c.selfID {
		m.Mine = true
	}
	return m
}

func chatJoinRequestFrom(o *Object) *ChatJoinRequest {
	if o == nil || o.Name != "updateBotChatInviteRequester" {
		return nil
	}
	r := &ChatJoinRequest{
		FromID: o.Int("user_id"),
		Date:   time.Unix(o.Int("date"), 0),
		About:  o.Str("about"),
		Raw:    o,
	}
	if peer := o.Obj("peer"); peer != nil {
		r.ChatID = peerToChatID(peer)
	}
	if inv := o.Obj("invite"); inv != nil {
		r.InviteLink = inv.Str("link")
	}
	return r
}

func reactionNames(list []any) []string {
	var out []string
	for _, v := range list {
		ro, ok := v.(*Object)
		if !ok {
			continue
		}
		switch ro.Name {
		case "reactionEmoji":
			out = append(out, ro.Str("emoticon"))
		case "reactionCustomEmoji":
			out = append(out, "custom:"+strconv.FormatInt(ro.Int("document_id"), 10))
		case "reactionPaid":
			out = append(out, "paid")
		}
	}
	return out
}

func messageReactionFrom(o *Object) *MessageReaction {
	if o == nil || o.Name != "updateBotMessageReaction" {
		return nil
	}
	r := &MessageReaction{
		MessageID: int(o.Int("msg_id")),
		Date:      time.Unix(o.Int("date"), 0),
		Old:       reactionNames(o.List("old_reactions")),
		New:       reactionNames(o.List("new_reactions")),
		Raw:       o,
	}
	if peer := o.Obj("peer"); peer != nil {
		r.ChatID = peerToChatID(peer)
	}
	if actor := o.Obj("actor"); actor != nil {
		r.FromID = peerToChatID(actor)
	}
	return r
}

func shippingQueryFrom(o *Object, c *Client) *ShippingQuery {
	if o == nil || o.Name != "updateBotShippingQuery" {
		return nil
	}
	q := &ShippingQuery{ID: o.Int("query_id"), FromID: o.Int("user_id"), Payload: string(bytesOf(o.Get("payload"))), Raw: o, client: c}
	if a := o.Obj("shipping_address"); a != nil {
		q.Address = ShippingAddress{
			Country:  a.Str("country_iso2"),
			State:    a.Str("state"),
			City:     a.Str("city"),
			Line1:    a.Str("street_line1"),
			Line2:    a.Str("street_line2"),
			Postcode: a.Str("post_code"),
		}
	}
	return q
}

func preCheckoutQueryFrom(o *Object, c *Client) *PreCheckoutQuery {
	if o == nil || o.Name != "updateBotPrecheckoutQuery" {
		return nil
	}
	return &PreCheckoutQuery{
		ID:               o.Int("query_id"),
		FromID:           o.Int("user_id"),
		Payload:          string(bytesOf(o.Get("payload"))),
		Currency:         o.Str("currency"),
		TotalAmount:      o.Int("total_amount"),
		ShippingOptionID: o.Str("shipping_option_id"),
		Raw:              o,
		client:           c,
	}
}

func businessConnectionFrom(o *Object) *BusinessConnection {
	if o == nil || o.Name != "updateBotBusinessConnect" {
		return nil
	}
	conn := o.Obj("connection")
	if conn == nil {
		return nil
	}
	return &BusinessConnection{
		ID:      conn.Str("connection_id"),
		UserID:  conn.Int("user_id"),
		DCID:    int(conn.Int("dc_id")),
		Date:    time.Unix(conn.Int("date"), 0),
		Enabled: !conn.Bool("disabled"),
		Raw:     o,
	}
}

// updateLeaves unwraps an update container into the individual updates inside.
func updateLeaves(o *Object) []*Object {
	switch o.Name {
	case "updateShort":
		if u := o.Obj("update"); u != nil {
			return []*Object{u}
		}
	case "updates", "updatesCombined":
		var out []*Object
		for _, u := range o.List("updates") {
			if uo, ok := u.(*Object); ok {
				out = append(out, uo)
			}
		}
		return out
	}
	return []*Object{o}
}

func notify[T any](ctx context.Context, hs []func(context.Context, T), v T) {
	for _, h := range hs {
		go func(h func(context.Context, T)) {
			defer func() {
				if r := recover(); r != nil {
					fmt.Fprintf(os.Stderr, "gogram: handler panic: %v\n", r)
				}
			}()
			h(ctx, v)
		}(h)
	}
}

func (c *Client) dispatchExtras(ctx context.Context, o *Object) {
	for _, u := range updateLeaves(o) {
		switch u.Name {
		case "updateBotInlineQuery":
			if v := inlineQueryFrom(u, c); v != nil {
				c.cmu.Lock()
				hs := append([]func(context.Context, *InlineQuery){}, c.extras.inlineQuery...)
				c.cmu.Unlock()
				notify(ctx, hs, v)
			}
		case "updateBotInlineSend":
			if v := chosenInlineResultFrom(u); v != nil {
				c.cmu.Lock()
				hs := append([]func(context.Context, *ChosenInlineResult){}, c.extras.chosenInline...)
				c.cmu.Unlock()
				notify(ctx, hs, v)
			}
		case "updateMessagePoll":
			if v := pollFrom(u); v != nil {
				c.cmu.Lock()
				hs := append([]func(context.Context, *Poll){}, c.extras.poll...)
				c.cmu.Unlock()
				notify(ctx, hs, v)
			}
		case "updateMessagePollVote":
			if v := pollAnswerFrom(u); v != nil {
				c.cmu.Lock()
				hs := append([]func(context.Context, *PollAnswer){}, c.extras.pollAnswer...)
				c.cmu.Unlock()
				notify(ctx, hs, v)
			}
		case "updateChatParticipant", "updateChannelParticipant":
			if v := chatMemberFrom(u, c); v != nil {
				c.cmu.Lock()
				hs := append([]func(context.Context, *ChatMemberUpdated){}, c.extras.chatMember...)
				c.cmu.Unlock()
				notify(ctx, hs, v)
			}
		case "updateBotChatInviteRequester":
			if v := chatJoinRequestFrom(u); v != nil {
				c.cmu.Lock()
				hs := append([]func(context.Context, *ChatJoinRequest){}, c.extras.joinRequest...)
				c.cmu.Unlock()
				notify(ctx, hs, v)
			}
		case "updateBotMessageReaction":
			if v := messageReactionFrom(u); v != nil {
				c.cmu.Lock()
				hs := append([]func(context.Context, *MessageReaction){}, c.extras.reaction...)
				c.cmu.Unlock()
				notify(ctx, hs, v)
			}
		case "updateBotShippingQuery":
			if v := shippingQueryFrom(u, c); v != nil {
				c.cmu.Lock()
				hs := append([]func(context.Context, *ShippingQuery){}, c.extras.shipping...)
				c.cmu.Unlock()
				notify(ctx, hs, v)
			}
		case "updateBotPrecheckoutQuery":
			if v := preCheckoutQueryFrom(u, c); v != nil {
				c.cmu.Lock()
				hs := append([]func(context.Context, *PreCheckoutQuery){}, c.extras.preCheckout...)
				c.cmu.Unlock()
				notify(ctx, hs, v)
			}
		case "updateBotBusinessConnect":
			if v := businessConnectionFrom(u); v != nil {
				c.cmu.Lock()
				hs := append([]func(context.Context, *BusinessConnection){}, c.extras.business...)
				c.cmu.Unlock()
				notify(ctx, hs, v)
			}
		}
	}
}

// OnInlineQuery registers a handler for inline queries.
func (c *Client) OnInlineQuery(h func(context.Context, *InlineQuery)) {
	c.cmu.Lock()
	c.extras.inlineQuery = append(c.extras.inlineQuery, h)
	c.cmu.Unlock()
}

// OnChosenInlineResult registers a handler for results picked from inline results.
func (c *Client) OnChosenInlineResult(h func(context.Context, *ChosenInlineResult)) {
	c.cmu.Lock()
	c.extras.chosenInline = append(c.extras.chosenInline, h)
	c.cmu.Unlock()
}

// OnPoll registers a handler for polls and their results.
func (c *Client) OnPoll(h func(context.Context, *Poll)) {
	c.cmu.Lock()
	c.extras.poll = append(c.extras.poll, h)
	c.cmu.Unlock()
}

// OnPollAnswer registers a handler for single votes in a poll.
func (c *Client) OnPollAnswer(h func(context.Context, *PollAnswer)) {
	c.cmu.Lock()
	c.extras.pollAnswer = append(c.extras.pollAnswer, h)
	c.cmu.Unlock()
}

// OnChatMember registers a handler for membership changes in chats the bot is in.
func (c *Client) OnChatMember(h func(context.Context, *ChatMemberUpdated)) {
	c.cmu.Lock()
	c.extras.chatMember = append(c.extras.chatMember, h)
	c.cmu.Unlock()
}

// OnChatJoinRequest registers a handler for join requests made through invite links.
func (c *Client) OnChatJoinRequest(h func(context.Context, *ChatJoinRequest)) {
	c.cmu.Lock()
	c.extras.joinRequest = append(c.extras.joinRequest, h)
	c.cmu.Unlock()
}

// OnMessageReaction registers a handler for reactions on messages.
func (c *Client) OnMessageReaction(h func(context.Context, *MessageReaction)) {
	c.cmu.Lock()
	c.extras.reaction = append(c.extras.reaction, h)
	c.cmu.Unlock()
}

// OnShippingQuery registers a handler for shipping questions during checkout.
func (c *Client) OnShippingQuery(h func(context.Context, *ShippingQuery)) {
	c.cmu.Lock()
	c.extras.shipping = append(c.extras.shipping, h)
	c.cmu.Unlock()
}

// OnPreCheckoutQuery registers a handler for the last step of a payment.
func (c *Client) OnPreCheckoutQuery(h func(context.Context, *PreCheckoutQuery)) {
	c.cmu.Lock()
	c.extras.preCheckout = append(c.extras.preCheckout, h)
	c.cmu.Unlock()
}

// OnBusinessConnection registers a handler for business account connections.
func (c *Client) OnBusinessConnection(h func(context.Context, *BusinessConnection)) {
	c.cmu.Lock()
	c.extras.business = append(c.extras.business, h)
	c.cmu.Unlock()
}
