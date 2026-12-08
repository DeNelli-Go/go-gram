package ext

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	gogram "denelli.in/gogram/gogram"
)

func msg(text string) *Context {
	return &Context{Message: &gogram.Message{Text: text, ChatID: 5, FromID: 7}}
}

func cb(data string) *Context {
	return &Context{Callback: &gogram.CallbackQuery{Data: []byte(data), ChatID: 5, FromID: 7}}
}

func noop(context.Context, *Context) error { return nil }

func TestCommandMatching(t *testing.T) {
	var got []string
	d := NewDispatcher()
	d.Add(NewCommand("/Start", func(_ context.Context, c *Context) error {
		got = append(got, "start:"+strings.Join(c.Args(), ","))
		return nil
	}))
	ctx := context.Background()
	for _, text := range []string{"/start", "/START a b", "/start@mybot x", "start", "/starting", "hello /start"} {
		d.Process(ctx, msg(text))
	}
	want := []string{"start:", "start:a,b", "start:x"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestFirstMatchPerGroupAndGroupOrder(t *testing.T) {
	var order []string
	rec := func(name string) HandlerFunc {
		return func(context.Context, *Context) error { order = append(order, name); return nil }
	}
	d := NewDispatcher()
	d.AddToGroup(2, NewMessage(nil, rec("g2")))
	d.AddToGroup(0, NewMessage(nil, rec("g0a")))
	d.AddToGroup(0, NewMessage(nil, rec("g0b"))) // shadowed by g0a
	d.AddToGroup(1, NewCommand("x", rec("g1")))  // does not match plain text
	if !d.Process(context.Background(), msg("hi")) {
		t.Fatal("update not handled")
	}
	if strings.Join(order, ",") != "g0a,g2" {
		t.Fatalf("order %v", order)
	}
	if d.Process(context.Background(), cb("x")) {
		t.Fatal("message handlers took a callback")
	}
}

func TestEndGroupsStops(t *testing.T) {
	var n int
	d := NewDispatcher()
	d.AddToGroup(0, NewMessage(nil, func(context.Context, *Context) error { n++; return ErrEndGroups }))
	d.AddToGroup(1, NewMessage(nil, func(context.Context, *Context) error { n += 10; return nil }))
	d.Process(context.Background(), msg("a"))
	if n != 1 {
		t.Fatalf("later group ran, n=%d", n)
	}
}

func TestContinueGroupsIsNotAnError(t *testing.T) {
	var errs int
	d := NewDispatcher()
	d.OnError(func(context.Context, *Context, Handler, error) error { errs++; return nil })
	d.AddToGroup(0, NewMessage(nil, func(context.Context, *Context) error { return ErrContinueGroups }))
	d.Process(context.Background(), msg("a"))
	if errs != 0 {
		t.Fatal("ErrContinueGroups reached the error handler")
	}
}

func TestErrorAndPanicGoToErrorHandler(t *testing.T) {
	boom := errors.New("boom")
	var seen []string
	d := NewDispatcher()
	d.OnError(func(_ context.Context, _ *Context, h Handler, err error) error {
		seen = append(seen, h.Name()+":"+err.Error())
		return nil
	})
	d.AddToGroup(0, NewCommand("a", func(context.Context, *Context) error { return boom }))
	d.AddToGroup(1, NewCommand("b", func(context.Context, *Context) error { panic("oops") }))
	d.Process(context.Background(), msg("/a"))
	d.Process(context.Background(), msg("/b"))
	want := "command:a:boom|command:b:panic: oops"
	if strings.Join(seen, "|") != want {
		t.Fatalf("got %q", strings.Join(seen, "|"))
	}
}

func TestErrorHandlerCanEndGroups(t *testing.T) {
	var later bool
	d := NewDispatcher()
	d.OnError(func(context.Context, *Context, Handler, error) error { return ErrEndGroups })
	d.AddToGroup(0, NewMessage(nil, func(context.Context, *Context) error { return errors.New("x") }))
	d.AddToGroup(1, NewMessage(nil, func(context.Context, *Context) error { later = true; return nil }))
	d.Process(context.Background(), msg("a"))
	if later {
		t.Fatal("group after a failing handler still ran")
	}
}

func TestMiddlewareOrderAndShortCircuit(t *testing.T) {
	var trace []string
	mw := func(name string) Middleware {
		return func(next HandlerFunc) HandlerFunc {
			return func(ctx context.Context, c *Context) error {
				trace = append(trace, name+">")
				err := next(ctx, c)
				trace = append(trace, "<"+name)
				return err
			}
		}
	}
	d := NewDispatcher()
	d.Use(mw("outer"), mw("inner"))
	d.Add(NewMessage(nil, func(context.Context, *Context) error { trace = append(trace, "h"); return nil }))
	d.Process(context.Background(), msg("a"))
	if strings.Join(trace, " ") != "outer> inner> h <inner <outer" {
		t.Fatalf("trace %v", trace)
	}

	trace = nil
	d2 := NewDispatcher()
	d2.Use(func(next HandlerFunc) HandlerFunc {
		return func(ctx context.Context, c *Context) error {
			if c.FromID() != 1 {
				return nil // blocks everyone but user 1
			}
			return next(ctx, c)
		}
	})
	d2.Add(NewMessage(nil, func(context.Context, *Context) error { trace = append(trace, "h"); return nil }))
	d2.Process(context.Background(), msg("a"))
	if len(trace) != 0 {
		t.Fatal("middleware did not short-circuit")
	}
}

func TestContextValuesFlowThroughMiddleware(t *testing.T) {
	var got any
	d := NewDispatcher()
	d.Use(func(next HandlerFunc) HandlerFunc {
		return func(ctx context.Context, c *Context) error { c.Set("who", c.FromID()); return next(ctx, c) }
	})
	d.Add(NewMessage(nil, func(_ context.Context, c *Context) error { got, _ = c.Get("who"); return nil }))
	d.Process(context.Background(), msg("a"))
	if got != int64(7) {
		t.Fatalf("got %v", got)
	}
}

func TestCallbackPrefixes(t *testing.T) {
	var hits []string
	d := NewDispatcher()
	d.Add(NewCallback(func(_ context.Context, c *Context) error {
		hits = append(hits, "vote:"+string(c.Callback.Data))
		return nil
	}, "vote:"))
	d.AddToGroup(1, NewCallback(func(_ context.Context, c *Context) error { hits = append(hits, "any"); return nil }))
	d.Process(context.Background(), cb("vote:up"))
	d.Process(context.Background(), cb("other"))
	if strings.Join(hits, ",") != "vote:vote:up,any,any" {
		t.Fatalf("hits %v", hits)
	}
}

func TestMessageFilter(t *testing.T) {
	var n int
	d := NewDispatcher()
	d.Add(NewMessage(gogram.And(gogram.Text(), gogram.Not(gogram.AnyCommand())), func(context.Context, *Context) error { n++; return nil }))
	d.Process(context.Background(), msg("plain"))
	d.Process(context.Background(), msg("/cmd"))
	d.Process(context.Background(), msg(""))
	if n != 1 {
		t.Fatalf("n=%d", n)
	}
}

func TestArgsAndIDsOnCallback(t *testing.T) {
	c := cb("x")
	if c.Args() != nil || c.ChatID() != 5 || c.FromID() != 7 {
		t.Fatal("callback context accessors")
	}
	if got := msg("/echo  a   b ").Args(); len(got) != 2 || got[1] != "b" {
		t.Fatalf("args %v", got)
	}
	if err := (&Context{}).Reply(context.Background(), "x"); err == nil {
		t.Fatal("reply on an empty context succeeded")
	}
}

func TestDispatchConcurrencyLimit(t *testing.T) {
	d := NewDispatcher()
	d.MaxConcurrent(2)
	var cur, peak int32
	var mu sync.Mutex
	d.Add(NewMessage(nil, func(context.Context, *Context) error {
		n := atomic.AddInt32(&cur, 1)
		mu.Lock()
		if n > peak {
			peak = n
		}
		mu.Unlock()
		time.Sleep(20 * time.Millisecond)
		atomic.AddInt32(&cur, -1)
		return nil
	}))
	for i := 0; i < 8; i++ {
		d.Dispatch(context.Background(), msg("a"))
	}
	d.Wait()
	if peak > 2 || peak == 0 {
		t.Fatalf("peak concurrency %d", peak)
	}
}

func TestDispatchStopsWaitingWhenContextEnds(t *testing.T) {
	d := NewDispatcher()
	d.MaxConcurrent(1)
	release := make(chan struct{})
	var ran int32
	d.Add(NewMessage(nil, func(context.Context, *Context) error { atomic.AddInt32(&ran, 1); <-release; return nil }))
	ctx, cancel := context.WithCancel(context.Background())
	d.Dispatch(ctx, msg("a"))
	time.Sleep(20 * time.Millisecond)
	d.Dispatch(ctx, msg("b")) // queued behind the first
	cancel()
	close(release)
	d.Wait()
	if atomic.LoadInt32(&ran) != 1 {
		t.Fatalf("ran %d", ran)
	}
}
