package gogram

import (
	"context"
	"errors"
)

// GetMessage fetches one message by id from a chat, channel or private chat.
func (c *Client) GetMessage(ctx context.Context, peer any, id int) (*Message, error) {
	return c.fetchMessage(ctx, peer, TL("inputMessageID", "id", id))
}

// GetReplyTarget fetches the message that msgID replies to. Unlike GetMessage
// it lets Telegram resolve the reply, which also works for messages the bot
// could not otherwise read (for example another bot's post in a group).
func (c *Client) GetReplyTarget(ctx context.Context, peer any, msgID int) (*Message, error) {
	return c.fetchMessage(ctx, peer, TL("inputMessageReplyTo", "id", msgID))
}

func (c *Client) fetchMessage(ctx context.Context, peer any, ref *Object) (*Message, error) {
	ip, err := c.inputPeer(ctx, peer)
	if err != nil {
		return nil, err
	}
	ids := []any{ref}
	var req *Object
	if ip.Name == "inputPeerChannel" {
		ic, err := c.inputChannel(ctx, peer)
		if err != nil {
			return nil, err
		}
		req = TL("channels.getMessages", "channel", ic, "id", ids)
	} else {
		req = TL("messages.getMessages", "id", ids)
	}
	v, err := c.Invoke(ctx, req)
	if err != nil {
		return nil, err
	}
	o, _ := v.(*Object)
	if o == nil {
		return nil, errors.New("gogram: unexpected getMessages result")
	}
	c.cache(v)
	for _, mv := range o.List("messages") {
		if mo, ok := mv.(*Object); ok && mo.Name == "message" {
			return c.messageFrom(mo), nil
		}
	}
	return nil, errors.New("gogram: message not found")
}

// MediaInfo returns the file name and MIME type of the message's media. The
// name is empty when the media has none (photos, voice notes).
func (m *Message) MediaInfo() (fileName, mime string) {
	if m.Raw == nil {
		return "", ""
	}
	md := m.Raw.Obj("media")
	if md == nil {
		return "", ""
	}
	switch md.Name {
	case "messageMediaPhoto":
		return "", "image/jpeg"
	case "messageMediaDocument":
		d := md.Obj("document")
		if d == nil {
			return "", ""
		}
		for _, a := range d.List("attributes") {
			if ao, ok := a.(*Object); ok && ao.Name == "documentAttributeFilename" {
				fileName = ao.Str("file_name")
			}
		}
		return fileName, d.Str("mime_type")
	}
	return "", ""
}
