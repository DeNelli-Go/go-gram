package gogram

// Keyboards build reply_markup TL objects. Attach them to a message with the
// Markup option:
//
//	kb := gogram.NewInlineKeyboard()
//	kb.Row(gogram.CallbackButton("Yes", "vote:yes"), gogram.CallbackButton("No", "vote:no"))
//	kb.Row(gogram.URLButton("Results", "https://example.com"))
//	c.SendMessage(ctx, chat, "Your pick?", gogram.Markup(kb.Object()))

// InlineKeyboard is an inline keyboard markup builder.
type InlineKeyboard struct {
	rows [][]*Object
}

func NewInlineKeyboard() *InlineKeyboard { return &InlineKeyboard{} }

// Row appends a row of buttons.
func (k *InlineKeyboard) Row(buttons ...*Object) *InlineKeyboard {
	if len(buttons) > 0 {
		k.rows = append(k.rows, buttons)
	}
	return k
}

// Object returns the replyInlineMarkup TL object.
func (k *InlineKeyboard) Object() *Object {
	rows := make([]any, len(k.rows))
	for i, r := range k.rows {
		btns := make([]any, len(r))
		for j, b := range r {
			btns[j] = b
		}
		rows[i] = TL("keyboardButtonRow", "buttons", btns)
	}
	return TL("replyInlineMarkup", "rows", rows)
}

// CallbackButton sends data back as a CallbackQuery when pressed.
func CallbackButton(text, data string) *Object {
	return TL("keyboardButtonCallback", "text", text, "data", []byte(data))
}

// URLButton opens a link.
func URLButton(text, url string) *Object {
	return TL("keyboardButtonUrl", "text", text, "url", url)
}

// SwitchInlineButton opens an inline query in any chat. If sameChat is set,
// the query stays in the current chat.
func SwitchInlineButton(text, query string, sameChat bool) *Object {
	if sameChat {
		return TL("keyboardButtonSwitchInline", "text", text, "query", query, "same_peer", true)
	}
	return TL("keyboardButtonSwitchInline", "text", text, "query", query)
}

// WebAppButton opens a Web App.
func WebAppButton(text, url string) *Object {
	return TL("keyboardButtonWebView", "text", text, "url", url)
}

// GameButton launches an HTML5 game.
func GameButton(text string) *Object {
	return TL("keyboardButtonGame", "text", text)
}

// ReplyKeyboard is a bot keyboard replacing the user's system keyboard.
type ReplyKeyboard struct {
	rows      []any
	resize    bool
	singleUse bool
	selective bool
	persist   bool
	placehold string
}

func NewReplyKeyboard() *ReplyKeyboard { return &ReplyKeyboard{} }

// Resize fits the keyboard to the buttons. Onetime hides it after one use.
// Placeholder sets the input field hint.
func (k *ReplyKeyboard) Options(resize, onetime bool, placeholder string) *ReplyKeyboard {
	k.resize, k.singleUse, k.placehold = resize, onetime, placeholder
	return k
}

// Row appends a row of text buttons.
func (k *ReplyKeyboard) Row(texts ...string) *ReplyKeyboard {
	btns := make([]any, len(texts))
	for i, t := range texts {
		btns[i] = TL("keyboardButton", "text", t)
	}
	if len(btns) > 0 {
		k.rows = append(k.rows, TL("keyboardButtonRow", "buttons", btns))
	}
	return k
}

// RowContact appends a row with a share-my-phone-number button.
func (k *ReplyKeyboard) RowContact(text string) *ReplyKeyboard {
	k.rows = append(k.rows, TL("keyboardButtonRow", "buttons",
		[]any{TL("keyboardButtonRequestPhone", "text", text)}))
	return k
}

// RowLocation appends a row with a share-location button.
func (k *ReplyKeyboard) RowLocation(text string) *ReplyKeyboard {
	k.rows = append(k.rows, TL("keyboardButtonRow", "buttons",
		[]any{TL("keyboardButtonRequestGeoLocation", "text", text)}))
	return k
}

// Object returns the replyKeyboardMarkup TL object.
func (k *ReplyKeyboard) Object() *Object {
	o := TL("replyKeyboardMarkup", "rows", k.rows)
	if k.resize {
		o.Fields["resize"] = true
	}
	if k.singleUse {
		o.Fields["single_use"] = true
	}
	if k.selective {
		o.Fields["selective"] = true
	}
	if k.persist {
		o.Fields["persistent"] = true
	}
	if k.placehold != "" {
		o.Fields["placeholder"] = k.placehold
	}
	return o
}

// ForceReplyObject asks the user to reply to the bot's message.
func ForceReplyObject(placeholder string) *Object {
	o := TL("replyKeyboardForceReply", "single_use", true)
	if placeholder != "" {
		o.Fields["placeholder"] = placeholder
	}
	return o
}

// HideKeyboardObject removes a bot reply keyboard.
func HideKeyboardObject() *Object {
	return TL("replyKeyboardHide", "selective", false)
}
