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
	gogram "denelli.in/gogram/gogram"
)

var (
	mu     sync.Mutex
	clicks = map[int64]int{}
)

func counterKeyboard(n int) gogram.SendOption {
	kb := gogram.NewInlineKeyboard().Row(
		gogram.CallbackButton(fmt.Sprintf("clicked %d", n), "count:up"),
		gogram.CallbackButton("reset", "count:reset"),
	)
	return gogram.Markup(kb.Object())
}

func start(ctx context.Context, c *ext.Context) error {
	return c.Reply(ctx, "Hi. Try /count, /echo hello, /id or /help.")
}

func help(ctx context.Context, c *ext.Context) error {
	return c.Reply(ctx, "/start\n/help\n/echo <text>\n/id\n/count")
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

	d := ext.NewDispatcher()
	d.Use(timed)
	d.OnError(func(_ context.Context, _ *ext.Context, h ext.Handler, err error) error {
		log.Printf("%s failed: %v", h.Name(), err)
		return nil
	})
	d.Add(ext.NewCommand("start", start))
	d.Add(ext.NewCommand("help", help))
	d.Add(ext.NewCommand("echo", echo))
	d.Add(ext.NewCommand("id", id))
	d.Add(ext.NewCommand("count", count))
	d.Add(ext.NewCallback(press, "count:"))
	// group 1 runs for every message, even one a command already took
	d.AddToGroup(1, ext.NewMessage(gogram.And(gogram.Text(), gogram.Incoming()), func(_ context.Context, c *ext.Context) error {
		log.Printf("message in %d: %q", c.ChatID(), c.Message.Text)
		return nil
	}))

	log.Println("listening, press Ctrl+C to stop")
	if err := ext.NewUpdater(client, d).Start(ctx); err != nil && ctx.Err() == nil {
		log.Fatal(err)
	}
}
