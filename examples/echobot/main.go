// Echo bot: replies to every message and answers /start and /ping.
//
//	export GOGRAM_API_ID=123456 GOGRAM_API_HASH=abcdef... GOGRAM_BOT_TOKEN=123:ABC...
//	go run ./examples/echobot
package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"strconv"

	gogram "github.com/shamilhabeebnelli/go-gram/gogram"
)

func main() {
	id, _ := strconv.Atoi(os.Getenv("GOGRAM_API_ID"))
	c := gogram.NewClient(gogram.Config{APIID: id, APIHash: os.Getenv("GOGRAM_API_HASH"), SessionFile: "echobot.session"})
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	if err := c.LoginBot(ctx, os.Getenv("GOGRAM_BOT_TOKEN")); err != nil {
		log.Fatal(err)
	}
	me, err := c.GetMe(ctx)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("logged in as @%s", me.Username)

	c.OnCommand("start", func(ctx context.Context, m *gogram.Message, _ string) {
		m.Reply(ctx, "Hello! Send me any text and I will echo it back.")
	})
	c.OnCommand("ping", func(ctx context.Context, m *gogram.Message, _ string) {
		m.Reply(ctx, "pong")
	})
	c.OnMessage(func(ctx context.Context, m *gogram.Message) {
		if m.Out || m.Text == "" {
			return
		}
		if _, _, isCmd := m.Command(); isCmd {
			return
		}
		if _, err := m.Reply(ctx, m.Text); err != nil {
			log.Println("reply failed:", err)
		}
	})
	log.Println("listening, press Ctrl+C to stop")
	if err := c.Run(ctx); err != nil && ctx.Err() == nil {
		log.Fatal(err)
	}
}
