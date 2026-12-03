package gogram

import "regexp"

// Filter decides whether a Message reaches a handler. Filters compose with
// And, Or and Not.
type Filter func(*Message) bool

// And passes when every filter passes.
func And(fs ...Filter) Filter {
	return func(m *Message) bool {
		for _, f := range fs {
			if f != nil && !f(m) {
				return false
			}
		}
		return true
	}
}

// Or passes when at least one filter passes.
func Or(fs ...Filter) Filter {
	return func(m *Message) bool {
		for _, f := range fs {
			if f != nil && f(m) {
				return true
			}
		}
		return len(fs) == 0
	}
}

// Not inverts a filter.
func Not(f Filter) Filter { return func(m *Message) bool { return !f(m) } }

// Text passes for messages with non-empty text.
func Text() Filter { return func(m *Message) bool { return m.Text != "" } }

// AnyCommand passes for messages starting with "/".
func AnyCommand() Filter {
	return func(m *Message) bool { _, _, ok := m.Command(); return ok }
}

// FromUser passes for messages sent by one of the given user ids.
func FromUser(ids ...int64) Filter {
	return func(m *Message) bool {
		for _, id := range ids {
			if m.FromID == id {
				return true
			}
		}
		return false
	}
}

// InChat passes for messages in one of the given chat ids.
func InChat(ids ...int64) Filter {
	return func(m *Message) bool {
		for _, id := range ids {
			if m.ChatID == id {
				return true
			}
		}
		return false
	}
}

// Private passes for direct messages.
func Private() Filter { return func(m *Message) bool { return m.ChatID > 0 && !m.Post } }

// Groups passes for basic groups and supergroups.
func Groups() Filter { return func(m *Message) bool { return m.ChatID < 0 && !m.Post } }

// ChannelPosts passes for channel posts.
func ChannelPosts() Filter { return func(m *Message) bool { return m.Post } }

// Outgoing passes for messages sent by the logged-in account.
func Outgoing() Filter { return func(m *Message) bool { return m.Out } }

// Incoming passes for messages sent by others.
func Incoming() Filter { return func(m *Message) bool { return !m.Out } }

// HasMedia passes for messages carrying any media.
func HasMedia() Filter { return func(m *Message) bool { return m.MediaType != "" } }

// Media passes for messages carrying one of the given media kinds
// ("photo", "document", "video", "audio", "voice", "sticker", ...).
func Media(kinds ...string) Filter {
	return func(m *Message) bool {
		for _, k := range kinds {
			if m.MediaType == k {
				return true
			}
		}
		return false
	}
}

// Regex passes when the pattern matches the message text. An invalid pattern
// never matches.
func Regex(pattern string) Filter {
	re, err := regexp.Compile(pattern)
	if err != nil {
		return func(*Message) bool { return false }
	}
	return func(m *Message) bool { return re.MatchString(m.Text) }
}

// Func adapts a plain function to a Filter.
func Func(f func(*Message) bool) Filter { return f }
