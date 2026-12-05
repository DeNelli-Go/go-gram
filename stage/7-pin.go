package gogram

import "context"

func pinRequest(peer *Object, id int, silent, unpin bool) *Object {
	args := []any{"peer", peer, "id", id}
	if silent {
		args = append(args, "silent", true)
	}
	if unpin {
		args = append(args, "unpin", true)
	}
	return TL("messages.updatePinnedMessage", args...)
}

func pinnedSearchRequest(peer *Object) *Object {
	return TL("messages.search", "peer", peer, "q", "", "filter", TL("inputMessagesFilterPinned"),
		"min_date", 0, "max_date", 0, "offset_id", 0, "add_offset", 0, "limit", 1,
		"max_id", 0, "min_id", 0, "hash", int64(0))
}

// PinMessage pins a message. silent suppresses the notification.
func (c *Client) PinMessage(ctx context.Context, peer any, id int, silent bool) error {
	ip, err := c.inputPeer(ctx, peer)
	if err != nil {
		return err
	}
	_, err = c.Invoke(ctx, pinRequest(ip, id, silent, false))
	return err
}

// UnpinMessage unpins one message.
func (c *Client) UnpinMessage(ctx context.Context, peer any, id int) error {
	ip, err := c.inputPeer(ctx, peer)
	if err != nil {
		return err
	}
	_, err = c.Invoke(ctx, pinRequest(ip, id, false, true))
	return err
}

// UnpinAllMessages unpins every pinned message in a chat.
func (c *Client) UnpinAllMessages(ctx context.Context, peer any) error {
	ip, err := c.inputPeer(ctx, peer)
	if err != nil {
		return err
	}
	_, err = c.Invoke(ctx, TL("messages.unpinAllMessages", "peer", ip))
	return err
}

// PinnedMessage returns the most recently pinned message, or nil when the
// chat has none.
func (c *Client) PinnedMessage(ctx context.Context, peer any) (*Message, error) {
	ip, err := c.inputPeer(ctx, peer)
	if err != nil {
		return nil, err
	}
	v, err := c.Invoke(ctx, pinnedSearchRequest(ip))
	if err != nil {
		return nil, err
	}
	o, _ := v.(*Object)
	if o == nil {
		return nil, nil
	}
	c.cache(v)
	for _, mv := range o.List("messages") {
		if mo, ok := mv.(*Object); ok && mo.Name == "message" {
			return c.messageFrom(mo), nil
		}
	}
	return nil, nil
}
