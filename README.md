<p align="center"><img src="assets/1-logo.png" width="160" alt="N-GO logo"></p>

# Go-Gram

A small Telegram MTProto client library for Go, for users and bots. Written from Telegram's public protocol documentation. Idiomatic Go: contexts, goroutines for handlers, standard library crypto.

> Unofficial. Go-Gram is not affiliated with or endorsed by Telegram. It uses the Telegram API, so every app built with it must follow the [Telegram API Terms of Service](https://core.telegram.org/api/terms) and use its own `api_id` from [my.telegram.org](https://my.telegram.org).

**Status: work in progress, tested at every stage.** Working today: the MTProto core, the full generated API surface in [`raw`](raw), the high-level layer (typed users/chats/messages, formatted text, filters, message CRUD, callback queries, keyboards), media upload and download, gap recovery (`updates.getDifference`) with automatic reconnect, multiple connections with media data centers, CDN downloads, SOCKS5 proxies, and secret chats (end-to-end encrypted text and service messages). Session files can be encrypted with a passphrase. See [What is tested](#what-is-tested) before relying on it.

## Layout

- [`gogram`](gogram): the high-level API - client, methods, types, filters, updates, media, keyboards, sync.
- [`tl`](tl): the TL codec - schema, `Object`, marshal/unmarshal.
- [`raw`](raw): the generated API surface - every constructor, class and method of layer 225 with typed fields.
- [`secret`](secret): secret chats - Diffie-Hellman key agreement, MTProto 2.0 message encryption, layer-73 wire format, sequence numbers and the chat state machine.
- `internal/mtproto`: the wire protocol - transport, auth key exchange, sessions, crypto, proxies.
- [`examples`](examples): a bot and a user login.

## Install

```sh
go get github.com/shamilhabeebnelli/go-gram/gogram
```

Go 1.24 or newer. No dependencies outside the standard library.

## The raw package: the whole Telegram API, typed

`raw` is generated from the TL schema (layer 225) embedded in the library: all 1604 constructors as Go structs, all 617 abstract types as `...Class` sum interfaces, and all 793 RPC methods as request structs with an `Invoke` wrapper. Regenerate with `python3 scripts/gen_api.py` after a schema update.

```go
import (
	"context"

	gogram "github.com/shamilhabeebnelli/go-gram/gogram"
	"github.com/shamilhabeebnelli/go-gram/raw"
)

func resolve(ctx context.Context, c *gogram.Client, name string) (*raw.ContactsResolvedPeer, error) {
	req := &raw.ContactsResolveUsername{Username: name}
	res, err := req.Invoke(ctx, c) // typed: ContactsResolvedPeerClass
	if err != nil {
		return nil, err
	}
	return res.(*raw.ContactsResolvedPeer), nil
}
```

Anything the typed layer does not model yet remains reachable as dynamic `*gogram.Object` values through the same codec, so `raw` and the core mix freely.

## Quick start: a bot

```go
package main

import (
	"context"
	"log"
	"os"
	"strconv"

	gogram "github.com/shamilhabeebnelli/go-gram/gogram"
)

func main() {
	id, _ := strconv.Atoi(os.Getenv("GOGRAM_API_ID"))
	c := gogram.NewClient(gogram.Config{APIID: id, APIHash: os.Getenv("GOGRAM_API_HASH"), SessionFile: "bot.session"})
	ctx := context.Background()

	if err := c.LoginBot(ctx, os.Getenv("GOGRAM_BOT_TOKEN")); err != nil {
		log.Fatal(err)
	}
	c.OnCommand("start", func(ctx context.Context, m *gogram.Message, args string) {
		m.Reply(ctx, "Hello!")
	})
	c.OnMessage(func(ctx context.Context, m *gogram.Message) {
		if !m.Out && m.Text != "" {
			m.Reply(ctx, m.Text) // echo
		}
	})
	log.Fatal(c.Run(ctx))
}
```

More: [`examples/echobot`](examples/echobot) and [`examples/userlogin`](examples/userlogin) (phone number, login code, optional 2FA password).

## API

| Call | What it does |
| --- | --- |
| `NewClient(Config)` | Create a client. `Config` takes `APIID`, `APIHash`, `SessionFile`, `SessionPassphrase`, `DC`, `Test`, `Proxy`. |
| `Connect(ctx)` | Open a connection. Reuses the saved auth key, or runs the key exchange. |
| `LoginBot(ctx, token)` | Sign in as a bot. |
| `LoginUser(ctx, phone, codeFn, passwordFn)` | Sign in as a user, with 2FA support. |
| `SendMessage(ctx, peer, text, opts...)` | Send text to a user id, group id, `-100…` channel id, `"me"` or `"@username"`. Returns the sent `*Message`. |
| `EditMessage(ctx, peer, id, text, opts...)` | Edit one of your messages. |
| `DeleteMessages(ctx, peer, ids...)` | Delete messages, revoking for everyone where possible. |
| `ForwardMessages(ctx, to, from, ids...)` | Forward messages without quoting. |
| `GetMe(ctx)` | The logged-in account as a typed `*User`. |
| `GetUser(ctx, peer)` | A user's profile as a typed `*User`. |
| `GetChat(ctx, peer)` | A group, supergroup or channel as a typed `*Chat`. |
| `SendPhoto(ctx, peer, src, caption, opts...)` | Upload and send a picture. `src` is a path, `[]byte` or `io.Reader`. |
| `SendDocument/SendVideo/SendAudio/SendVoice` | Upload and send files with `DocumentOption` metadata (dimensions, streaming, audio meta, file name, MIME). |
| `Message.Download(ctx)` / `DownloadTo(ctx, w)` | Download a message's photo or document in 512 KiB chunks. |
| `OnMessage(h, filters...)`, `OnCommand`, `OnCallbackQuery` | Register handlers; each runs in its own goroutine. |
| `Run(ctx)` | Receive updates and dispatch handlers. Reconnects automatically with backoff and resyncs missed updates through `updates.getDifference`. |
| `Invoke(ctx, gogram.TL("method.name", "field", value, ...))` | Call **any** method of the Telegram API. |

Every constructor and method of Telegram's layer 225 schema (1,611 types, 793 methods) is available through `Invoke` and `TL(...)`, because the codec reads the schema at start-up. Optional fields are set by passing them; flags are computed for you:

```go
res, err := c.Invoke(ctx, gogram.TL("users.getUsers", "id", []*gogram.Object{gogram.TL("inputUserSelf")}))
```

Results are `*gogram.Object` values with `Str`, `Int`, `Bool`, `Obj`, `List` and `Get` accessors.

## Formatted text, filters and buttons

`Config.Proxy` routes every connection (the main one and media data centers) through a SOCKS5 proxy: `Proxy: "socks5://user:pass@127.0.0.1:1080"`. Downloads that live on another data center are followed automatically: the client opens an extra connection there, imports your authorization onto it (`auth.exportAuthorization`/`auth.importAuthorization`, cached in the session file) and retries after `FILE_MIGRATE`. Files served from Telegram's CDN cache are fetched from the CDN over an unauthorized connection (`upload.getCdnFile`), decrypted (AES-256-CTR), verified against the signed SHA-256 chunk hashes and refetched from the main data center when the CDN asks for a reupload.

`Config.ParseMode` (or the `Parse(...)` option per message) formats outgoing text: `"html"` for `<b>`, `<i>`, `<u>`, `<s>`, `<code>`, `<pre>`, `<a href>`, `<spoiler>`, `<blockquote>`, or `"markdown"` for `**bold**`, `__italic__`, `--underline--`, `~~strike~~`, `||spoiler||`, backtick code, triple-backtick pre and `[text](url)`. Entity offsets are computed in UTF-16 units, emoji included.

Handlers can be narrowed with filters that compose:

```go
c.OnMessage(echo, gogram.And(gogram.Text(), gogram.Private(), gogram.Not(gogram.AnyCommand())))
c.OnMessage(photos, gogram.Media("photo"))
```

Inline keyboards are built with `NewInlineKeyboard` and attached with `Markup(...)`; presses arrive through `OnCallbackQuery`, and `query.Answer(ctx, text, alert)` acknowledges them:

```go
kb := gogram.NewInlineKeyboard()
kb.Row(gogram.CallbackButton("Yes", "vote:yes"), gogram.CallbackButton("No", "vote:no"))
kb.Row(gogram.URLButton("Results", "https://example.com"))
c.SendMessage(ctx, chat, "Your pick?", gogram.Markup(kb.Object()))
```

Bot reply keyboards (`NewReplyKeyboard`, with contact/location request buttons), `ForceReplyObject` and `HideKeyboardObject` work the same way.

## Secret chats and encrypted sessions

```go
c.OnSecretRequest(func(ctx context.Context, r gogram.SecretRequest) bool { return true }) // accept every request
c.OnSecretMessage(func(ctx context.Context, m *gogram.SecretMessage) { fmt.Println(m.Text) })
id, _ := c.RequestSecretChat(ctx, "@someone")
c.SendSecret(ctx, id, "hello", gogram.SelfDestruct(30))
```

Secret chats are saved in the session file. Set `Config.SessionPassphrase` to encrypt that file with AES-256-GCM (key from PBKDF2-HMAC-SHA256). Leave it empty for a plain JSON file; an existing plain file is encrypted on its next save once a passphrase is set. Opening an encrypted file without the right passphrase fails with `ErrSessionPassphrase`.

## What is tested

Checked against real Telegram servers (run `GOGRAM_LIVE=1 go test -run Live -v`):

- The full key exchange (DH checks, RSA, AES-IGE, nonce hashes) with Telegram's data center 2, and three encrypted ping/pong round trips.
- An API call wrapped in `invokeWithLayer` + `initConnection`, answered by Telegram with a proper RPC error that is decoded.

Checked by unit tests (`go test ./...`, no network):

- The TL codec: published constructor ids, string encoding, flags, vectors, round trips of 300+ constructors from the schema.
- AES-IGE, factorization, RSA padding shape, MTProto 2.0 key derivation, the SRP (2FA) maths against an independent server-side computation.
- Session storage: PBKDF2-HMAC-SHA256 against a published vector, AES-256-GCM round trips, wrong or missing passphrase, tampering of header and body, atomic 0600 writes, and migrating a plain file.
- Secret chats: DH parameter and public value checks, the key fingerprint and key schedule against independent vectors, encryption round trips in both directions, tamper rejection, every service action on the wire, the handshake, sequence number parity, duplicates and gaps, session persistence, and a full two-client conversation through an in-memory server. Secret chat media is not decoded yet.
- Update decoding into messages, access hash caching, chat id mapping.

**Not yet verified with a live account** (needs an `api_id` and a bot token or phone, so it has not been run in CI): bot login, user login, sending and receiving real messages, the 2FA password step. They are implemented from the protocol description; please report problems.

## Rules for apps built with it

- Get your own `api_id` and `api_hash`. Never share them or commit session files (`*.session` is in `.gitignore`).
- Do not put "Telegram" in your app's name and do not use the Telegram logo.
- Tell your users that your app uses the Telegram API.

## License

Copyright (c) 2026 Shamil Habeeb Nelli.

go-gram is free software: you can redistribute it and/or modify it under the terms of the GNU Lesser General Public License as published by the Free Software Foundation, either version 3 of the License, or (at your option) any later version. See [COPYING](COPYING) (GNU GPL-3.0) and [COPYING.lesser](COPYING.lesser) (GNU LGPL-3.0).

The bundled `schema_data.go` (regenerate with `scripts/gen_schema.py`) is derived from Telegram's public API schema ([core.telegram.org/schema](https://core.telegram.org/schema)).

Made by Shamil Habeeb Nelli (denelli), [denelli.in](https://www.denelli.in).
