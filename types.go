package gogram

import "fmt"

// User is a Telegram user or bot account.
type User struct {
	ID        int64
	FirstName string
	LastName  string
	Username  string
	Phone     string
	Bot       bool
	Verified  bool
	Premium   bool
	Deleted   bool
	Scam      bool
	Fake      bool
	Support   bool
	Self      bool
	Raw       *Object
}

func userFromObject(o *Object) *User {
	if o == nil || o.Name != "user" {
		return nil
	}
	return &User{
		ID: o.Int("id"), FirstName: o.Str("first_name"), LastName: o.Str("last_name"),
		Username: o.Str("username"), Phone: o.Str("phone"),
		Bot: o.Bool("bot"), Verified: o.Bool("verified"), Premium: o.Bool("premium"),
		Deleted: o.Bool("deleted"), Scam: o.Bool("scam"), Fake: o.Bool("fake"),
		Support: o.Bool("support"), Self: o.Bool("self"), Raw: o,
	}
}

// Name returns the display name.
func (u *User) Name() string {
	n := u.FirstName
	if u.LastName != "" {
		if n != "" {
			n += " "
		}
		n += u.LastName
	}
	return n
}

// Mention returns an HTML mention link for parse mode "html".
func (u *User) Mention() string {
	return fmt.Sprintf(`<a href="tg://user?id=%d">%s</a>`, u.ID, u.Name())
}

// ChatType classifies a Chat.
type ChatType string

const (
	ChatPrivate    ChatType = "private"
	ChatGroup      ChatType = "group"
	ChatSupergroup ChatType = "supergroup"
	ChatChannel    ChatType = "channel"
)

// Chat is a group, supergroup or channel.
type Chat struct {
	ID           int64 // Bot API style: groups negative, channels -100<id>
	Type         ChatType
	Title        string
	Username     string
	About        string
	MembersCount int
	Raw          *Object
}

func chatFromObject(o *Object) *Chat {
	if o == nil {
		return nil
	}
	switch o.Name {
	case "chat", "chatForbidden":
		return &Chat{ID: -o.Int("id"), Type: ChatGroup, Title: o.Str("title"),
			MembersCount: int(o.Int("participants_count")), Raw: o}
	case "channel", "channelForbidden":
		t := ChatChannel
		if o.Bool("megagroup") || o.Bool("gigagroup") {
			t = ChatSupergroup
		}
		return &Chat{ID: channelBase - o.Int("id"), Type: t, Title: o.Str("title"),
			Username: o.Str("username"), Raw: o}
	}
	return nil
}

// MessageEntity is one formatting span inside a message text.
// Offsets are UTF-16 code units, matching Telegram's convention.
type MessageEntity struct {
	Type          string // "bold", "italic", "text_url", ...
	Offset        int
	Length        int
	URL           string // text_url
	UserID        int64  // mention_name
	Language      string // pre
	CustomEmojiID int64  // custom_emoji
}

var entityKind = map[string]string{
	"messageEntityBold": "bold", "messageEntityItalic": "italic",
	"messageEntityUnderline": "underline", "messageEntityStrike": "strike",
	"messageEntityCode": "code", "messageEntityPre": "pre",
	"messageEntityTextUrl": "text_url", "messageEntityUrl": "url",
	"messageEntityMention": "mention", "messageEntityMentionName": "mention_name",
	"messageEntityHashtag": "hashtag", "messageEntityCashtag": "cashtag",
	"messageEntityBotCommand": "bot_command", "messageEntityEmail": "email",
	"messageEntityPhone": "phone", "messageEntitySpoiler": "spoiler",
	"messageEntityBlockquote": "blockquote", "messageEntityBankCard": "bank_card",
	"messageEntityCustomEmoji": "custom_emoji",
}

func entitiesFromObjects(list []any) []MessageEntity {
	var out []MessageEntity
	for _, v := range list {
		o, ok := v.(*Object)
		if !ok {
			continue
		}
		kind := entityKind[o.Name]
		if kind == "" {
			kind = o.Name
		}
		out = append(out, MessageEntity{
			Type: kind, Offset: int(o.Int("offset")), Length: int(o.Int("length")),
			URL: o.Str("url"), UserID: o.Int("user_id"), Language: o.Str("language"),
			CustomEmojiID: o.Int("document_id"),
		})
	}
	return out
}
