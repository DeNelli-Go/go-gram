// Package ext is a handler framework on top of gogram, in the style of
// gotgbot's ext package. A Dispatcher sorts updates into handler groups,
// middleware wraps every handler, and an Updater feeds it from a Client.
//
//	d := ext.NewDispatcher()
//	d.Add(ext.NewCommand("start", start))
//	d.Add(ext.NewMessage(gogram.And(gogram.Text(), gogram.Private()), echo))
//	u := ext.NewUpdater(client, d)
//	u.Start(ctx)
package ext
