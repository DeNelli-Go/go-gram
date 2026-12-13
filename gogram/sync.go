package gogram

import (
	"context"
	"errors"
	"time"
)

func i32(v int64) int32 { return int32(v) }

// updateState is the account-wide updates cursor (updates.getState).
type updateState struct {
	pts  int32
	qts  int32
	seq  int32
	date int32
}

// loadState fetches the current updates cursor. Called when Run starts.
func (c *Client) loadState(ctx context.Context) error {
	v, err := c.Invoke(ctx, TL("updates.getState"))
	if err != nil {
		return err
	}
	o, ok := v.(*Object)
	if !ok {
		return errors.New("gogram: unexpected getState answer")
	}
	c.smu.Lock()
	c.state = updateState{pts: i32(o.Int("pts")), qts: i32(o.Int("qts")), seq: i32(o.Int("seq")), date: i32(o.Int("date"))}
	c.smu.Unlock()
	return nil
}

// ptsCarrying lists updates counted in the account pts sequence.
func updatePts(u *Object) (pts, count int32, ok bool) {
	switch u.Name {
	case "updateNewMessage", "updateReadMessagesContents", "updateDeleteMessages",
		"updateEditMessage", "updateReadHistoryInbox", "updateReadHistoryOutbox",
		"updateWebPage", "updatePinnedMessages", "updateFolderPeers",
		"updateNewScheduledMessage", "updateDeleteScheduledMessages",
		"updateSentMessageReaction", "updateMessageReactions", "updateSavedMessagesHistory":
		return i32(u.Int("pts")), i32(u.Int("pts_count")), true
	}
	return 0, 0, false
}

// applyUpdateState orders incoming server pushes against the updates cursor.
// It reports the object to dispatch (nil to drop a duplicate) and whether a
// gap was detected that needs updates.getDifference recovery.
func (c *Client) applyUpdateState(o *Object) (dispatch *Object, gap bool) {
	c.smu.Lock()
	defer c.smu.Unlock()
	gapPts := false
	// check advances the pts cursor for one update and reports whether the
	// update is new. Duplicates and out-of-order updates keep the cursor and
	// must not be dispatched again.
	check := func(u *Object) bool {
		pts, count, ok := updatePts(u)
		if !ok {
			return true
		}
		switch {
		case c.state.pts == 0:
			c.state.pts = pts
		case pts > c.state.pts+count:
			gapPts = true
		case pts <= c.state.pts:
			return false
		default:
			c.state.pts = pts
		}
		return true
	}
	switch o.Name {
	case "updateShort":
		u := o.Obj("update")
		if u == nil {
			return nil, false
		}
		if !check(u) {
			return nil, false
		}
		if d := i32(o.Int("date")); d != 0 {
			c.state.date = d
		}
		if gapPts {
			return nil, true // updates.getDifference replays this one
		}
		return o, gapPts
	case "updateShortMessage", "updateShortChatMessage", "updateShortSentMessage":
		pts, count := i32(o.Int("pts")), i32(o.Int("pts_count"))
		switch {
		case c.state.pts == 0:
			c.state.pts = pts
		case pts > c.state.pts+count:
			gapPts = true
		case pts <= c.state.pts:
			return nil, false // duplicate or out of order
		default:
			c.state.pts = pts
		}
		if d := i32(o.Int("date")); d != 0 {
			c.state.date = d
		}
		if gapPts {
			return nil, true // updates.getDifference replays this one
		}
		return o, gapPts
	case "updates", "updatesCombined":
		var start, end int32
		if o.Name == "updates" {
			start, end = i32(o.Int("seq")), i32(o.Int("seq"))
		} else {
			start, end = i32(o.Int("seq_start")), i32(o.Int("seq_end"))
		}
		if start != 0 {
			switch {
			case c.state.seq == 0:
			case start > c.state.seq+1:
				return nil, true // missing whole batches: recover
			case end <= c.state.seq:
				return nil, false // already seen
			}
			c.state.seq = end
		}
		var fresh []any
		updates := o.List("updates")
		for _, u := range updates {
			if uo, ok := u.(*Object); ok {
				if check(uo) {
					fresh = append(fresh, u)
				}
			}
		}
		if d := i32(o.Int("date")); d != 0 {
			c.state.date = d
		}
		if gapPts {
			return nil, true // updates.getDifference replays these
		}
		if len(fresh) == 0 {
			return nil, gapPts
		}
		if len(fresh) == len(updates) {
			return o, gapPts
		}
		cp := &Object{Name: o.Name, Fields: make(map[string]any, len(o.Fields))}
		for k, v := range o.Fields {
			cp.Fields[k] = v
		}
		cp.Fields["updates"] = fresh
		return cp, gapPts
	}
	return o, false
}

// applySentState moves the updates cursor past an update the client caused
// itself. Send results carry a pts, and without this the next server push looks
// like a gap, so updates.getDifference replays the message that was already
// dispatched.
func (c *Client) applySentState(o *Object) {
	if o == nil {
		return
	}
	var pts int32
	switch o.Name {
	case "updateShortSentMessage":
		pts = i32(o.Int("pts"))
	case "updates", "updatesCombined":
		for _, u := range o.List("updates") {
			if uo, ok := u.(*Object); ok {
				if p, _, ok := updatePts(uo); ok {
					pts = p
				}
			}
		}
	default:
		return
	}
	if pts == 0 {
		return
	}
	c.smu.Lock()
	if pts > c.state.pts {
		c.state.pts = pts
	}
	c.smu.Unlock()
}

func (c *Client) getDifference(ctx context.Context, pts, qts, date int32) (*Object, error) {
	if c.diffFn != nil {
		return c.diffFn(ctx, pts, qts, date)
	}
	v, err := c.Invoke(ctx, TL("updates.getDifference", "pts", pts, "qts", qts, "date", date))
	if err != nil {
		return nil, err
	}
	o, ok := v.(*Object)
	if !ok {
		return nil, errors.New("gogram: unexpected getDifference answer")
	}
	return o, nil
}

// collectDifference walks updates.getDifference until the account is caught up,
// returning every missed update object to dispatch. The cursor is advanced as
// intermediate states arrive, so a crash mid-recovery resumes from the last
// complete slice.
func (c *Client) collectDifference(ctx context.Context) ([]*Object, error) {
	var out []*Object
	for {
		c.smu.Lock()
		st := c.state
		c.smu.Unlock()
		o, err := c.getDifference(ctx, st.pts, st.qts, st.date)
		if err != nil {
			return out, err
		}
		switch o.Name {
		case "updates.differenceEmpty":
			c.smu.Lock()
			c.state.date = i32(o.Int("date"))
			c.smu.Unlock()
			return out, nil
		case "updates.differenceTooLong":
			c.smu.Lock()
			c.state.pts = i32(o.Int("pts"))
			c.smu.Unlock()
			return out, nil
		case "updates.difference", "updates.differenceSlice":
			inter := o.Name == "updates.differenceSlice"
			key := "state"
			if inter {
				key = "intermediate_state"
			}
			st2 := o.Obj(key)
			if st2 == nil {
				return out, errors.New("gogram: difference without state")
			}
			c.cache(o.List("users"))
			c.cache(o.List("chats"))
			for _, x := range o.List("new_messages") {
				if m, ok := x.(*Object); ok {
					out = append(out, TL("updateNewMessage", "message", m, "pts", 0, "pts_count", 0))
				}
			}
			for _, x := range o.List("new_encrypted_messages") {
				if m, ok := x.(*Object); ok {
					out = append(out, TL("updateNewEncryptedMessage", "message", m, "qts", 0))
				}
			}
			for _, x := range o.List("other_updates") {
				if u, ok := x.(*Object); ok {
					out = append(out, u)
				}
			}
			c.smu.Lock()
			c.state = updateState{pts: i32(st2.Int("pts")), qts: i32(st2.Int("qts")), seq: i32(st2.Int("seq")), date: i32(st2.Int("date"))}
			c.smu.Unlock()
			if !inter {
				return out, nil
			}
		default:
			return out, errors.New("gogram: unknown difference type " + o.Name)
		}
	}
}

// recoverDifference catches the account up after a gap, single-flight.
func (c *Client) recoverDifference(ctx context.Context) {
	c.smu.Lock()
	if c.recovering {
		c.smu.Unlock()
		return
	}
	c.recovering = true
	c.smu.Unlock()
	defer func() {
		c.smu.Lock()
		c.recovering = false
		c.smu.Unlock()
	}()
	ms, err := c.collectDifference(ctx)
	if err != nil {
		return // the next gap or reconnect retries
	}
	for _, u := range ms {
		c.dispatch(ctx, u)
	}
}

// Run receives updates until ctx ends. When the connection drops it dials
// again with exponential backoff (1s doubling up to a minute) and resyncs
// missed updates with updates.getDifference before resuming.
func (c *Client) Run(ctx context.Context) error {
	if err := c.loadState(ctx); err != nil {
		return err
	}
	backoff := time.Second
	for {
		err := c.runOnce(ctx)
		if err == nil || ctx.Err() != nil {
			return ctx.Err()
		}
		for {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(backoff):
			}
			if rerr := c.reconnect(ctx); rerr != nil {
				backoff *= 2
				if backoff > time.Minute {
					backoff = time.Minute
				}
				continue
			}
			backoff = time.Second
			if lerr := c.loadState(ctx); lerr == nil {
				c.recoverDifference(ctx)
			}
			break
		}
	}
}

func (c *Client) runOnce(ctx context.Context) error {
	c.mu.Lock()
	s := c.sess
	c.mu.Unlock()
	if s == nil {
		return errors.New("gogram: not connected")
	}
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-s.Done():
			return s.Err()
		case u := <-s.Updates:
			d, gap := c.applyUpdateState(u)
			if d != nil {
				c.dispatch(ctx, d)
			}
			if gap {
				go c.recoverDifference(ctx)
			}
		case <-tick.C:
			pctx, cancel := context.WithTimeout(ctx, 20*time.Second)
			_, err := s.Ping(pctx)
			cancel()
			if err != nil {
				return err
			}
		}
	}
}
