<p align="center"><img src="assets/social.png" alt="go-gram" width="480"></p>

# go-gram

An unofficial Telegram MTProto client for Go. It works for both bots and user accounts, and it only needs the standard library.

I wrote it from Telegram's public protocol docs because I wanted something I could read end to end, with contexts and goroutines instead of callbacks bolted on. It now runs a real group-management bot in production, so the bot path (login, receiving updates, replying, keyboards, restarts) has had real use. The user-login path and secret chats have been exercised mostly through tests, so treat those with a bit more care.

Not affiliated with Telegram. Use your own `api_id` from [my.telegram.org](https://my.telegram.org) and follow the [API terms](https://core.telegram.org/api/terms).

## Install

```sh
go get denelli.in/gogram
```

Go 1.24 or newer. The code lives at [github.com/DeNelli-Go/go-gram](https://github.com/DeNelli-Go/go-gram), and the import path is `denelli.in/gogram`. Releases before v0.2.0 (v0.1.x) used `github.com/DeNelli-Go/go-gram` as the module path and still work under that name.

## A bot in a few lines

```go
package main

import (
	"context"
	"log"
	"os"
	"strconv"

	gogram "denelli.in/gogram/gogram"
)

func main() {
	id, _ := strconv.Atoi(os.Getenv("GOGRAM_API_ID"))
	c := gogram.NewClient(gogram.Config{
		APIID:       id,
		APIHash:     os.Getenv("GOGRAM_API_HASH"),
		SessionFile: "bot.session",
	})
	ctx := context.Background()

	if err := c.LoginBot(ctx, os.Getenv("GOGRAM_BOT_TOKEN")); err != nil {
		log.Fatal(err)
	}
	c.OnCommand("start", func(ctx context.Context, m *gogram.Message, args string) {
		m.Reply(ctx, "Hello!")
	})
	c.OnMessage(func(ctx context.Context, m *gogram.Message) {
		if !m.Out && m.Text != "" {
			m.Reply(ctx, m.Text)
		}
	})
	log.Fatal(c.Run(ctx))
}
```

Each handler runs in its own goroutine. `Run` reconnects with backoff and asks Telegram for whatever you missed (`updates.getDifference`), so a dropped connection doesn't lose messages.

There are three full examples in [`examples`](examples): `echobot`, `framebot` (the `ext` framework below) and `userlogin` (phone, code, optional 2FA password).

## Handler framework

If you'd rather not wire handlers by hand, the `ext` package gives you a dispatcher in the style of gotgbot: handlers in numbered groups (the first match in each group runs), middleware around every handler, an error handler that also catches panics, and an optional cap on how many updates run at once.

```go
d := ext.NewDispatcher()
d.Use(logging)
d.Add(ext.NewCommand("start", start))
d.Add(ext.NewCallback(press, "count:"))
d.AddToGroup(1, ext.NewMessage(gogram.Text(), logText))
ext.NewUpdater(c, d).Start(ctx)
```

A handler is `func(ctx, *ext.Context) error`. The context carries the message or callback query, `Args()`, `Reply()` and a small key/value store for middleware. Return `ext.ErrEndGroups` to stop later groups. See `examples/framebot`.

## What's in the box

- **High-level client** (`gogram`): users, chats and messages as typed values. Send, edit, delete and forward messages, upload and download media, formatted text (HTML or Markdown), inline and reply keyboards, callback queries, and filters you can combine with `And`, `Or` and `Not`.
- **The whole API** (`raw`): every constructor and method from layer 225, generated from Telegram's schema, as typed structs with an `Invoke` method. If the high-level client doesn't wrap something yet, you can still call it.
- **Handler framework** (`ext`): dispatcher, handler groups, middleware and an updater on top of the client.
- **Secret chats** (`secret`): end-to-end encrypted text and service messages. Media in secret chats isn't decoded yet.
- **Connection handling**: data center migration, extra connections for media data centers, CDN downloads with hash checks, SOCKS5 proxies, flood-wait handling.
- **Sessions**: a JSON file by default, or encrypted with a passphrase (AES-256-GCM, key from PBKDF2).

```go
// Anything in the schema works through Invoke.
res, err := c.Invoke(ctx, gogram.TL("users.getUsers",
	"id", []*gogram.Object{gogram.TL("inputUserSelf")}))
```

```go
// Typed version from the raw package.
req := &raw.ContactsResolveUsername{Username: "durov"}
res, err := req.Invoke(ctx, c)
```

Filters and keyboards:

```go
c.OnMessage(echo, gogram.And(gogram.Text(), gogram.Private(), gogram.Not(gogram.AnyCommand())))

kb := gogram.NewInlineKeyboard()
kb.Row(gogram.CallbackButton("Yes", "vote:yes"), gogram.CallbackButton("No", "vote:no"))
c.SendMessage(ctx, chat, "Your pick?", gogram.Markup(kb.Object()))
```

Peers can be a user id, a group id, a `-100…` channel id, `"me"` or `"@username"`.

## Layout

| Path | What it is |
| --- | --- |
| `gogram` | The client most people will use. |
| `raw` | Generated API surface. Regenerate with `python3 scripts/gen_api.py`. |
| `tl` | The TL codec. |
| `ext` | Dispatcher, handlers and middleware. |
| `secret` | Secret chats. |
| `internal/mtproto` | Transport, key exchange, sessions, crypto, proxies. |
| `examples` | Echo bot and user login. |

## Tests

`go test ./...` runs offline. It covers the codec, the crypto (against independent vectors), session encryption, the 2FA maths, update decoding and a full two-client secret chat through an in-memory server.

`GOGRAM_LIVE=1 go test -run Live -v` talks to Telegram's real data center 2: key exchange, encrypted round trips and a decoded RPC error.

## Using it in your own app

- Get your own `api_id` and `api_hash`, and keep them out of git. Session files (`*.session`) are already ignored.
- Don't put "Telegram" in your app's name and don't use their logo.
- Tell your users the app uses the Telegram API.

## Support

<p>
  <a href="https://t.me/GoGramUpdate"><img src="assets/telegram.svg" alt="Telegram" width="18" height="18" align="absmiddle"> Updates channel</a>
  &nbsp;&middot;&nbsp;
  <a href="https://t.me/GoGramSupportChat"><img src="assets/telegram.svg" alt="Telegram" width="18" height="18" align="absmiddle"> Support group</a>
</p>

Release notes and announcements in the channel, questions and discussion in the group.

## License

Copyright (c) 2026 Shamil Habeeb Nelli. Free software under the GNU LGPL 3.0 or later, with the GPL 3.0 text alongside. See [COPYING](COPYING) and [COPYING.lesser](COPYING.lesser).

The bundled schema data comes from Telegram's public [API schema](https://core.telegram.org/schema).

Made by [denelli](https://www.denelli.in).
