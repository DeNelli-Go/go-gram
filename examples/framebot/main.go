// Framework bot: commands, a button counter, middleware and an error
// handler, built on the ext package.
//
//	export GOGRAM_API_ID=123456 GOGRAM_API_HASH=abcdef... GOGRAM_BOT_TOKEN=123:ABC...
//	go run ./examples/framebot
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"time"

	"denelli.in/gogram/ext"
	"denelli.in/gogram/filters"
	gogram "denelli.in/gogram/gogram"
)

var (
	mu       sync.Mutex
	clicks   = map[int64]int{}
	lastChat int64
)

// notify reports an update in the last private chat the bot heard from, so the
// non-message handlers below have somewhere visible to answer.
func notify(ctx context.Context, client *gogram.Client, chatID int64, text string) {
	log.Printf("update: %s", text)
	chat := chatID
	if chat == 0 {
		mu.Lock()
		chat = lastChat
		mu.Unlock()
	}
	if chat == 0 {
		return
	}
	if _, err := client.SendMessage(ctx, chat, text); err != nil {
		log.Printf("%s: %v", text, err)
	}
}

func counterKeyboard(n int) gogram.SendOption {
	kb := gogram.NewInlineKeyboard().Row(
		gogram.CallbackButton(fmt.Sprintf("clicked %d", n), "count:up"),
		gogram.CallbackButton("reset", "count:reset"),
	)
	return gogram.Markup(kb.Object())
}

func start(ctx context.Context, c *ext.Context) error {
	return c.Reply(ctx, "Hi. Try /count, /echo hello, /id or /help. Inline works too: @nelli_prtest_dec26_bot <text>.")
}

func echo(ctx context.Context, c *ext.Context) error {
	args := c.Args()
	if len(args) == 0 {
		return c.Reply(ctx, "Usage: /echo <text>")
	}
	return c.Reply(ctx, strings.Join(args, " "))
}

func id(ctx context.Context, c *ext.Context) error {
	return c.Reply(ctx, fmt.Sprintf("chat %d, you %d", c.ChatID(), c.FromID()))
}

func count(ctx context.Context, c *ext.Context) error {
	return c.Reply(ctx, "Press the button.", counterKeyboard(0))
}

func press(ctx context.Context, c *ext.Context) error {
	q := c.Callback
	mu.Lock()
	if string(q.Data) == "count:reset" {
		clicks[q.FromID] = 0
	} else {
		clicks[q.FromID]++
	}
	n := clicks[q.FromID]
	mu.Unlock()
	if q.ChatID != 0 {
		if _, err := c.Client.EditMessage(ctx, q.ChatID, q.MessageID, "Press the button.", counterKeyboard(n)); err != nil {
			return err
		}
	}
	return q.Answer(ctx, strconv.Itoa(n), false)
}

func timed(next ext.HandlerFunc) ext.HandlerFunc {
	return func(ctx context.Context, c *ext.Context) error {
		t := time.Now()
		err := next(ctx, c)
		log.Printf("chat %d user %d took %s", c.ChatID(), c.FromID(), time.Since(t).Round(time.Millisecond))
		return err
	}
}

func main() {
	apiID, _ := strconv.Atoi(os.Getenv("GOGRAM_API_ID"))
	client := gogram.NewClient(gogram.Config{APIID: apiID, APIHash: os.Getenv("GOGRAM_API_HASH"), SessionFile: "framebot.session"})
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	if err := client.LoginBot(ctx, os.Getenv("GOGRAM_BOT_TOKEN")); err != nil {
		log.Fatal(err)
	}

	help := ext.NewHelp("Commands")
	conv := ext.NewConversation(
		[]ext.Handler{ext.NewCommand("name", func(ctx context.Context, c *ext.Context) error {
			if err := c.Reply(ctx, "What should I call you? /cancel to stop."); err != nil {
				return err
			}
			return ext.NextState("awaiting_name")
		})},
		map[string][]ext.Handler{
			"awaiting_name": {ext.NewMessage(nil, func(ctx context.Context, c *ext.Context) error {
				name := strings.TrimSpace(c.Message.Text)
				if err := c.Reply(ctx, "Hi "+name+"."); err != nil {
					return err
				}
				return ext.EndConversation()
			})},
		},
		[]ext.Handler{ext.NewCommand("cancel", func(ctx context.Context, c *ext.Context) error {
			return c.Reply(ctx, "Cancelled.")
		})},
		nil,
	)

	d := ext.NewDispatcher()
	d.Use(timed)
	d.OnError(func(_ context.Context, _ *ext.Context, h ext.Handler, err error) error {
		log.Printf("%s failed: %v", h.Name(), err)
		return nil
	})
	d.Add(help.Command("start", "say hello", start))
	d.Add(help.Command("echo", "repeat your text", echo))
	d.Add(help.Command("id", "show the chat and user id", id))
	d.Add(help.Command("count", "a button that counts presses", count))
	help.Add("name", "remember what to call you")
	d.Add(help.Handler())
	d.Add(conv)
	d.Add(ext.NewCallback(press, "count:"))
	// filters.Private, filters.Contains and the rest follow gotgbot's filter set
	d.Add(ext.NewMessage(gogram.And(filters.Private, filters.Contains("ping")), func(ctx context.Context, c *ext.Context) error {
		return c.Reply(ctx, "pong")
	}))
	d.Add(ext.NewInlineQuery(func(ctx context.Context, c *ext.Context) error {
		q := c.InlineQuery
		return q.Answer(ctx, []gogram.InlineResult{
			{ID: "echo", Title: "Echo: " + q.Query, Description: "the same text back", Text: q.Query},
			{ID: "upper", Title: "Upper", Description: "the same text in capitals", Text: strings.ToUpper(q.Query)},
		})
	}))
	d.Add(ext.NewChosenInlineResult(func(ctx context.Context, c *ext.Context) error {
		r := c.ChosenInlineResult
		notify(ctx, c.Client, 0, fmt.Sprintf("chosen inline result %q for %q", r.ResultID, r.Query))
		return nil
	}))
	d.Add(ext.NewPoll(func(ctx context.Context, c *ext.Context) error {
		p := c.Poll
		notify(ctx, c.Client, p.ChatID, fmt.Sprintf("poll %q: %d voters", p.Question, p.TotalVoters))
		return nil
	}))
	d.Add(ext.NewPollAnswer(func(ctx context.Context, c *ext.Context) error {
		a := c.PollAnswer
		notify(ctx, c.Client, 0, fmt.Sprintf("vote in poll %d from user %d", a.PollID, a.FromID))
		return nil
	}))
	d.Add(ext.NewMyChatMember(func(ctx context.Context, c *ext.Context) error {
		m := c.ChatMember
		notify(ctx, c.Client, m.ChatID, fmt.Sprintf("my membership in chat %d: %s -> %s", m.ChatID, m.OldStatus, m.NewStatus))
		return nil
	}))
	d.AddToGroup(1, ext.NewChatMember(func(ctx context.Context, c *ext.Context) error {
		m := c.ChatMember
		notify(ctx, c.Client, m.ChatID, fmt.Sprintf("chat %d: user %d %s -> %s", m.ChatID, m.UserID, m.OldStatus, m.NewStatus))
		return nil
	}))
	d.Add(ext.NewJoinRequest(func(ctx context.Context, c *ext.Context) error {
		r := c.JoinRequest
		notify(ctx, c.Client, r.ChatID, fmt.Sprintf("join request from user %d for chat %d", r.FromID, r.ChatID))
		return nil
	}))
	d.Add(ext.NewReaction(func(ctx context.Context, c *ext.Context) error {
		r := c.Reaction
		notify(ctx, c.Client, r.ChatID, fmt.Sprintf("reaction on message %d from user %d: %v -> %v", r.MessageID, r.FromID, r.Old, r.New))
		return nil
	}))
	d.Add(ext.NewShipping(func(ctx context.Context, c *ext.Context) error {
		q := c.Shipping
		notify(ctx, c.Client, 0, fmt.Sprintf("shipping query %d to %s", q.ID, q.Address.City))
		return q.Answer(ctx, nil)
	}))
	d.Add(ext.NewPreCheckout(func(ctx context.Context, c *ext.Context) error {
		q := c.PreCheckout
		notify(ctx, c.Client, 0, fmt.Sprintf("pre-checkout %d for %d %s", q.ID, q.TotalAmount, q.Currency))
		return q.Answer(ctx, true, "")
	}))
	d.Add(ext.NewBusinessConnection(func(ctx context.Context, c *ext.Context) error {
		b := c.Business
		notify(ctx, c.Client, 0, fmt.Sprintf("business connection %s enabled=%v", b.ID, b.Enabled))
		return nil
	}))
	// group 1 runs for every message, even one a command already took
	d.AddToGroup(2, ext.NewMessage(gogram.And(gogram.Text(), gogram.Incoming()), func(_ context.Context, c *ext.Context) error {
		log.Printf("message in %d: %q", c.ChatID(), c.Message.Text)
		mu.Lock()
		if c.Message.ChatID > 0 {
			lastChat = c.Message.ChatID
		}
		mu.Unlock()
		return nil
	}))

	log.Println("listening, press Ctrl+C to stop")
	if err := ext.NewUpdater(client, d).Start(ctx); err != nil && ctx.Err() == nil {
		log.Fatal(err)
	}
}
