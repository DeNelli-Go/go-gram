package gogram

import "testing"

func msg(text string, chat, from int64, out, post bool) *Message {
	return &Message{Text: text, ChatID: chat, FromID: from, Out: out, Post: post}
}

func TestFilterCombinators(t *testing.T) {
	m := msg("hi", 5, 7, false, false)
	if !And(Text(), Incoming())(m) {
		t.Fatal("and")
	}
	if Or(Outgoing(), FromUser(9))(m) {
		t.Fatal("or")
	}
	if !Not(Outgoing())(m) {
		t.Fatal("not")
	}
	if !FromUser(8, 7)(m) || !InChat(5)(m) || !Private()(m) {
		t.Fatal("from/inchat/private")
	}
	if Groups()(m) || ChannelPosts()(m) {
		t.Fatal("group/channel")
	}
}

func TestGroupChannelFilters(t *testing.T) {
	g := msg("x", -55, 7, false, false)
	if !Groups()(g) || Private()(g) {
		t.Fatal("group")
	}
	p := msg("x", channelBase-9, 0, false, true)
	if !ChannelPosts()(p) || Groups()(p) {
		t.Fatal("channel post")
	}
}

func TestRegexAndCommand(t *testing.T) {
	m := msg("/start hello", 5, 7, false, false)
	if !AnyCommand()(m) || !Regex("^/start")(m) {
		t.Fatal("command/regex")
	}
	if Regex("[invalid")(m) {
		t.Fatal("invalid regex should never match")
	}
}
