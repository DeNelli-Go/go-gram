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
}

// Start hooks the dispatcher up and runs the client's update loop until ctx
// ends or the loop fails.
func (u *Updater) Start(ctx context.Context) error {
	u.Hook(ctx)
	err := u.Client.Run(ctx)
	u.Dispatcher.Wait()
	return err
}
