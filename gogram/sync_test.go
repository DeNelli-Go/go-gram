package gogram

import (
	"context"
	"testing"
)

func nm(pts, count int32) *Object {
	return TL("updateNewMessage", "message", TL("message", "id", 1,
		"peer_id", TL("peerUser", "user_id", int64(7)), "date", 100), "pts", pts, "pts_count", count)
}

func TestPtsOrdering(t *testing.T) {
	c := &Client{}
	c.state = updateState{pts: 10}
	if _, gap := c.applyUpdateState(TL("updateShort", "update", nm(12, 1), "date", 1)); !gap {
		t.Fatal("skip 11 should be a gap")
	}
	if _, gap := c.applyUpdateState(TL("updateShort", "update", nm(10, 1), "date", 1)); gap {
		t.Fatal("duplicate is not a gap")
	}
	d, gap := c.applyUpdateState(TL("updateShort", "update", nm(11, 1), "date", 1))
	if gap || d == nil {
		t.Fatal("in-order update should dispatch")
	}
	if c.state.pts != 11 {
		t.Fatalf("pts %d", c.state.pts)
	}
}

func TestSeqGaps(t *testing.T) {
	c := &Client{}
	c.state = updateState{seq: 5}
	batch := func(start, end int32) *Object {
		return TL("updatesCombined", "updates", []any{nm(0, 0)}, "users", []any{}, "chats", []any{},
			"seq_start", start, "seq_end", end, "date", 1)
	}
	if d, gap := c.applyUpdateState(batch(8, 9)); !gap || d != nil {
		t.Fatal("skipped batches: expect drop+gap")
	}
	if d, gap := c.applyUpdateState(batch(4, 5)); gap || d != nil {
		t.Fatal("old batch: expect drop, no gap")
	}
	if d, gap := c.applyUpdateState(batch(6, 7)); gap || d == nil {
		t.Fatal("next batch: expect dispatch")
	}
	if c.state.seq != 7 {
		t.Fatalf("seq %d", c.state.seq)
	}
}

func TestCollectDifference(t *testing.T) {
	c := &Client{}
	c.state = updateState{pts: 20, qts: 0, date: 100}
	calls := 0
	c.diffFn = func(_ context.Context, pts, qts, date int32) (*Object, error) {
		calls++
		switch calls {
		case 1:
			if pts != 20 || date != 100 {
				t.Fatalf("first call pts=%d date=%d", pts, date)
			}
			return TL("updates.differenceSlice",
				"new_messages", []any{TL("message", "id", 5, "peer_id", TL("peerUser", "user_id", int64(7)), "date", 1)},
				"other_updates", []any{TL("updateUserName", "user_id", int64(7))},
				"users", []any{}, "chats", []any{},
				"intermediate_state", TL("updates.state", "pts", 25, "qts", 0, "seq", 9, "date", 200)), nil
		case 2:
			if pts != 25 || date != 200 {
				t.Fatalf("second call pts=%d date=%d", pts, date)
			}
			return TL("updates.difference",
				"new_messages", []any{},
				"other_updates", []any{TL("updateUserStatus", "user_id", int64(7))},
				"users", []any{}, "chats", []any{},
				"state", TL("updates.state", "pts", 26, "qts", 0, "seq", 10, "date", 300)), nil
		}
		t.Fatal("extra call")
		return nil, nil
	}
	got, err := c.collectDifference(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("calls %d", calls)
	}
	if len(got) != 3 || got[0].Name != "updateNewMessage" || got[1].Name != "updateUserName" || got[2].Name != "updateUserStatus" {
		t.Fatalf("%v", got)
	}
	if c.state.pts != 26 || c.state.seq != 10 || c.state.date != 300 {
		t.Fatalf("state %+v", c.state)
	}
}

func TestCollectDifferenceEmptyAndTooLong(t *testing.T) {
	c := &Client{}
	c.diffFn = func(_ context.Context, pts, qts, date int32) (*Object, error) {
		return TL("updates.differenceTooLong", "pts", 99), nil
	}
	got, err := c.collectDifference(context.Background())
	if err != nil || len(got) != 0 || c.state.pts != 99 {
		t.Fatalf("%v %v %+v", got, err, c.state)
	}
	c.diffFn = func(_ context.Context, pts, qts, date int32) (*Object, error) {
		if pts != 99 {
			t.Fatalf("pts %d", pts)
		}
		return TL("updates.differenceEmpty", "date", 555), nil
	}
	if _, err := c.collectDifference(context.Background()); err != nil || c.state.date != 555 {
		t.Fatalf("%v %+v", err, c.state)
	}
}

func TestDuplicateShortMessageDropped(t *testing.T) {
	c := &Client{}
	c.state = updateState{pts: 10}
	short := func() *Object {
		return TL("updateShortMessage", "id", 1, "user_id", int64(7), "message", "hi",
			"pts", 11, "pts_count", 1, "date", 1)
	}
	if d, gap := c.applyUpdateState(short()); gap || d == nil {
		t.Fatal("new message should dispatch, no gap")
	}
	if d, gap := c.applyUpdateState(short()); gap || d != nil {
		t.Fatal("same pts again: expect drop, no gap")
	}
}

func TestDuplicateInBatchDropped(t *testing.T) {
	c := &Client{}
	c.state = updateState{pts: 10}
	batch := func(us ...*Object) *Object {
		l := make([]any, len(us))
		for i, u := range us {
			l[i] = u
		}
		return TL("updates", "updates", l, "users", []any{}, "chats", []any{}, "seq", 0, "date", 1)
	}
	if d, _ := c.applyUpdateState(batch(nm(11, 1))); d == nil {
		t.Fatal("new batch update should dispatch")
	}
	if d, gap := c.applyUpdateState(batch(nm(11, 1))); gap || d != nil {
		t.Fatal("duplicate batch update: expect drop, no gap")
	}
	d, gap := c.applyUpdateState(batch(nm(11, 1), nm(12, 1)))
	if gap || d == nil {
		t.Fatal("mixed batch should dispatch the fresh update")
	}
	if got := len(d.List("updates")); got != 1 {
		t.Fatalf("expected 1 fresh update, got %d", got)
	}
	if u, _ := d.List("updates")[0].(*Object); u.Int("pts") != 12 {
		t.Fatal("kept update should be the new one")
	}
}

func TestSentMessageAdvancesPts(t *testing.T) {
	c := &Client{}
	c.state = updateState{pts: 10}
	// the bot answered a message, so the account pts moved on without a push
	c.applySentState(TL("updateShortSentMessage", "id", 5, "pts", 12, "pts_count", 1, "date", 2,
		"out", true))
	if c.state.pts != 12 {
		t.Fatalf("pts %d", c.state.pts)
	}
	if _, gap := c.applyUpdateState(TL("updateShort", "update", nm(13, 1), "date", 3)); gap {
		t.Fatal("next push after a send is not a gap")
	}
}

func TestSentMessageContainerAdvancesPts(t *testing.T) {
	c := &Client{}
	c.state = updateState{pts: 20}
	c.applySentState(TL("updates", "updates", []any{
		TL("updateMessageID", "id", 1, "random_id", int64(9)),
		nm(23, 1),
	}, "users", []any{}, "chats", []any{}, "seq", 0, "date", 4))
	if c.state.pts != 23 {
		t.Fatalf("pts %d", c.state.pts)
	}
}

func TestGapDoesNotDispatch(t *testing.T) {
	c := &Client{}
	c.state = updateState{pts: 10}
	d, gap := c.applyUpdateState(TL("updateShort", "update", nm(15, 1), "date", 1))
	if !gap || d != nil {
		t.Fatal("a push after a gap is recovered, not dispatched")
	}
	d, gap = c.applyUpdateState(TL("updateShortMessage", "id", 2, "user_id", int64(7), "message", "hi",
		"pts", 20, "pts_count", 1, "date", 1))
	if !gap || d != nil {
		t.Fatal("a short message after a gap is recovered, not dispatched")
	}
}
