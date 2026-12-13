// Package filters holds the message filters a gotgbot bot uses, named the same
// way, so porting a bot means changing the import and nothing else in its
// filter expressions.
//
// The Bot API fields an MTProto bot never receives (usernames on messages,
// checklists, widgets, guest bots, media groups, business connection ids) have
// no filter here rather than a filter that always says no.
package filters

import (
	"regexp"
	"strings"

	gogram "denelli.in/gogram/gogram"
)

// Filter is the shape every filter here has.
type Filter = gogram.Filter

// And passes when every filter passes.
func And(fs ...Filter) Filter { return gogram.And(fs...) }

// Or passes when at least one filter passes.
func Or(fs ...Filter) Filter { return gogram.Or(fs...) }

// Not inverts a filter.
func Not(f Filter) Filter { return gogram.Not(f) }

// All passes for every message.
func All(msg *gogram.Message) bool { return msg != nil }

// Text passes for messages with text.
func Text(msg *gogram.Message) bool { return msg.Text != "" }

// Caption passes for media messages with a caption.
func Caption(msg *gogram.Message) bool { return msg.Caption != "" }

// Command passes for messages that start with a command.
func Command(msg *gogram.Message) bool { _, _, ok := msg.Command(); return ok }

// Reply passes for messages that reply to another message.
func Reply(msg *gogram.Message) bool { return msg.ReplyToMessageID != 0 }

// ViaBot passes for messages sent through an inline bot.
func ViaBot(msg *gogram.Message) bool { return msg.ViaBotID != 0 }

// Edited passes for messages that were edited.
func Edited(msg *gogram.Message) bool { return !msg.EditDate.IsZero() }

// Forwarded passes for messages forwarded from another chat.
func Forwarded(msg *gogram.Message) bool { return msg.Forwarded }

// HasPrefix passes when the text starts with the prefix.
func HasPrefix(prefix string) Filter {
	return func(m *gogram.Message) bool { return strings.HasPrefix(m.Text, prefix) }
}

// HasSuffix passes when the text ends with the suffix.
func HasSuffix(suffix string) Filter {
	return func(m *gogram.Message) bool { return strings.HasSuffix(m.Text, suffix) }
}

// Contains passes when the text contains the substring.
func Contains(sub string) Filter {
	return func(m *gogram.Message) bool { return strings.Contains(m.Text, sub) }
}

// Equal passes when the text is exactly this.
func Equal(text string) Filter { return func(m *gogram.Message) bool { return m.Text == text } }

// Regex passes when the text matches the pattern.
func Regex(pattern string) Filter {
	re := regexp.MustCompile(pattern)
	return func(m *gogram.Message) bool { return re.MatchString(m.Text) }
}

// FromUserID passes for messages sent by this user.
func FromUserID(id int64) Filter { return func(m *gogram.Message) bool { return m.FromID == id } }

// ChatID passes for messages in this chat.
func ChatID(id int64) Filter { return func(m *gogram.Message) bool { return m.ChatID == id } }

// ChatType passes for one chat kind: "private", "group", "supergroup" or "channel".
func ChatType(kind string) Filter { return func(m *gogram.Message) bool { return m.ChatType == kind } }

// Private passes for private chats.
func Private(msg *gogram.Message) bool { return msg.ChatType == "private" }

// Group passes for basic groups.
func Group(msg *gogram.Message) bool { return msg.ChatType == "group" }

// Supergroup passes for supergroups.
func Supergroup(msg *gogram.Message) bool { return msg.ChatType == "supergroup" }

// Channel passes for channel posts.
func Channel(msg *gogram.Message) bool { return msg.ChatType == "channel" }

// ForwardFromUserID passes when the message was forwarded from this user.
func ForwardFromUserID(id int64) Filter {
	return func(m *gogram.Message) bool { return m.Forwarded && m.ForwardedFromID == id }
}

// ForwardFromChatID passes when the message was forwarded from this chat.
func ForwardFromChatID(id int64) Filter {
	return func(m *gogram.Message) bool { return m.Forwarded && m.ForwardedFromID == id }
}

// Photo passes for photos.
func Photo(msg *gogram.Message) bool { return msg.MediaType == "photo" }

// Video passes for videos.
func Video(msg *gogram.Message) bool { return msg.MediaType == "video" }

// Audio passes for audio files.
func Audio(msg *gogram.Message) bool { return msg.MediaType == "audio" }

// Voice passes for voice messages.
func Voice(msg *gogram.Message) bool { return msg.MediaType == "voice" }

// VideoNote passes for round video messages.
func VideoNote(msg *gogram.Message) bool { return msg.MediaType == "video_note" }

// Animation passes for GIF style animations.
func Animation(msg *gogram.Message) bool { return msg.MediaType == "animation" }

// Sticker passes for stickers.
func Sticker(msg *gogram.Message) bool { return msg.MediaType == "sticker" }

// Document passes for documents.
func Document(msg *gogram.Message) bool { return msg.MediaType == "document" }

// Contact passes for shared contacts.
func Contact(msg *gogram.Message) bool { return msg.MediaType == "contact" }

// Location passes for shared locations.
func Location(msg *gogram.Message) bool { return msg.MediaType == "location" }

// Venue passes for shared venues.
func Venue(msg *gogram.Message) bool { return msg.MediaType == "venue" }

// Dice passes for dice and darts.
func Dice(msg *gogram.Message) bool { return msg.MediaType == "dice" }

// Poll passes for polls sent in a chat.
func Poll(msg *gogram.Message) bool { return msg.MediaType == "poll" }

// MediaOf passes for any of the given media kinds.
func MediaOf(kinds ...string) Filter {
	return func(m *gogram.Message) bool {
		for _, k := range kinds {
			if m.MediaType == k {
				return true
			}
		}
		return false
	}
}

func action(names ...string) Filter {
	return func(m *gogram.Message) bool {
		for _, n := range names {
			if m.Action == n {
				return true
			}
		}
		return false
	}
}

// NewChatMembers passes for the service message a chat gets when someone joins.
func NewChatMembers(msg *gogram.Message) bool {
	return action("messageActionChatAddUser", "messageActionChatJoinedByLink")(msg)
}

// LeftChatMember passes for the service message when someone leaves.
func LeftChatMember(msg *gogram.Message) bool { return action("messageActionChatDeleteUser")(msg) }

// PinnedMessage passes for the service message when a message is pinned.
func PinnedMessage(msg *gogram.Message) bool { return action("messageActionPinMessage")(msg) }

// Migrate passes for either side of a group to supergroup migration.
func Migrate(msg *gogram.Message) bool {
	return action("messageActionChatMigrateTo", "messageActionChannelMigrateFrom")(msg)
}

// MigrateTo passes for the service message in the old group.
func MigrateTo(msg *gogram.Message) bool { return action("messageActionChatMigrateTo")(msg) }

// MigrateFrom passes for the service message in the new supergroup.
func MigrateFrom(msg *gogram.Message) bool { return action("messageActionChannelMigrateFrom")(msg) }

// Entities passes for messages with formatting entities.
func Entities(msg *gogram.Message) bool { return len(msg.Entities) > 0 }

// Entity passes for messages carrying one entity type, such as "bold".
func Entity(kind string) Filter {
	return func(m *gogram.Message) bool {
		for _, e := range m.Entities {
			if e.Type == kind {
				return true
			}
		}
		return false
	}
}

// CaptionEntities passes for media messages whose caption is formatted.
func CaptionEntities(msg *gogram.Message) bool { return len(msg.CaptionEntities) > 0 }

// CaptionEntity passes for media captions carrying one entity type.
func CaptionEntity(kind string) Filter {
	return func(m *gogram.Message) bool {
		for _, e := range m.CaptionEntities {
			if e.Type == kind {
				return true
			}
		}
		return false
	}
}

// AnyEntities passes when the text or the caption has entities.
func AnyEntities(msg *gogram.Message) bool {
	return len(msg.Entities) > 0 || len(msg.CaptionEntities) > 0
}

// AnyEntity passes when the text or the caption has an entity of this type.
func AnyEntity(kind string) Filter { return Or(Entity(kind), CaptionEntity(kind)) }
