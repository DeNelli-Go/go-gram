package gogram

import (
	"github.com/shamilhabeebnelli/go-gram/internal/mtproto"

	"context"
	"errors"
	"os"
	"testing"
	"time"
)

// Run with GOGRAM_LIVE=1: talks to a real Telegram data center (no account or api_id needed).
func TestLiveHandshakeAndPing(t *testing.T) {
	if os.Getenv("GOGRAM_LIVE") == "" {
		t.Skip("set GOGRAM_LIVE=1 to talk to Telegram")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	tr, err := mtproto.DialTransport(ctx, "149.154.167.51:443", "")
	if err != nil {
		t.Fatal(err)
	}
	ids := mtproto.NewMsgIDs()
	res, err := mtproto.GenerateAuthKey(ctx, tr, ids, 2)
	if err != nil {
		t.Fatal("key exchange:", err)
	}
	t.Logf("auth key created, salt %x, clock offset %ds", res.Salt, res.TimeOffset)
	s := mtproto.NewSession(tr, ids, res.Key, res.Salt)
	defer s.Close()
	for i := 0; i < 3; i++ {
		rtt, err := s.Ping(ctx)
		if err != nil {
			t.Fatal("encrypted ping:", err)
		}
		t.Logf("pong %d in %s", i+1, rtt)
	}
}

func TestLiveClientRPCError(t *testing.T) {
	if os.Getenv("GOGRAM_LIVE") == "" {
		t.Skip("set GOGRAM_LIVE=1 to talk to Telegram")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	c := NewClient(Config{APIID: 1, APIHash: "deadbeef"})
	if err := c.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_, err := c.Invoke(ctx, TL("auth.sendCode", "phone_number", "+10000000000", "api_id", 1, "api_hash", "deadbeef", "settings", TL("codeSettings")))
	t.Logf("server answered: %v", err)
	var re *RPCError
	if !errors.As(err, &re) {
		t.Fatalf("expected a Telegram RPC error, got %v", err)
	}
}
