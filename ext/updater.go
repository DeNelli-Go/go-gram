package ext

import (
	"context"

	gogram "denelli.in/gogram/gogram"
)

// Updater connects a logged-in Client to a Dispatcher.
type Updater struct {
	Client     *gogram.Client
	Dispatcher *Dispatcher
}

// NewUpdater returns an updater for the client and dispatcher.
func NewUpdater(c *gogram.Client, d *Dispatcher) *Updater {
	return &Updater{Client: c, Dispatcher: d}
}

// Hook subscribes the dispatcher to the client's messages and button
// presses without starting the update loop. Start calls it for you.
func (u *Updater) Hook(ctx context.Context) {
	u.Client.OnMessage(func(_ context.Context, m *gogram.Message) {
		u.Dispatcher.Dispatch(ctx, &Context{Client: u.Client, Message: m})
	})
	u.Client.OnCallbackQuery(func(_ context.Context, q *gogram.CallbackQuery) {
		u.Dispatcher.Dispatch(ctx, &Context{Client: u.Client, Callback: q})
	})
	u.Client.OnInlineQuery(func(_ context.Context, q *gogram.InlineQuery) {
		u.Dispatcher.Dispatch(ctx, &Context{Client: u.Client, InlineQuery: q})
	})
	u.Client.OnChosenInlineResult(func(_ context.Context, r *gogram.ChosenInlineResult) {
		u.Dispatcher.Dispatch(ctx, &Context{Client: u.Client, ChosenInlineResult: r})
	})
	u.Client.OnPoll(func(_ context.Context, p *gogram.Poll) {
		u.Dispatcher.Dispatch(ctx, &Context{Client: u.Client, Poll: p})
	})
	u.Client.OnPollAnswer(func(_ context.Context, a *gogram.PollAnswer) {
		u.Dispatcher.Dispatch(ctx, &Context{Client: u.Client, PollAnswer: a})
	})
	u.Client.OnChatMember(func(_ context.Context, m *gogram.ChatMemberUpdated) {
		u.Dispatcher.Dispatch(ctx, &Context{Client: u.Client, ChatMember: m})
	})
	u.Client.OnChatJoinRequest(func(_ context.Context, r *gogram.ChatJoinRequest) {
		u.Dispatcher.Dispatch(ctx, &Context{Client: u.Client, JoinRequest: r})
	})
	u.Client.OnMessageReaction(func(_ context.Context, r *gogram.MessageReaction) {
		u.Dispatcher.Dispatch(ctx, &Context{Client: u.Client, Reaction: r})
	})
	u.Client.OnShippingQuery(func(_ context.Context, q *gogram.ShippingQuery) {
		u.Dispatcher.Dispatch(ctx, &Context{Client: u.Client, Shipping: q})
	})
	u.Client.OnPreCheckoutQuery(func(_ context.Context, q *gogram.PreCheckoutQuery) {
		u.Dispatcher.Dispatch(ctx, &Context{Client: u.Client, PreCheckout: q})
	})
	u.Client.OnBusinessConnection(func(_ context.Context, b *gogram.BusinessConnection) {
		u.Dispatcher.Dispatch(ctx, &Context{Client: u.Client, Business: b})
	})
}

// Start hooks the dispatcher up and runs the client's update loop until ctx
// ends or the loop fails.
func (u *Updater) Start(ctx context.Context) error {
	u.Hook(ctx)
	err := u.Client.Run(ctx)
	u.Dispatcher.Wait()
	return err
}
