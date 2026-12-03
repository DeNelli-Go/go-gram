package raw

import (
	"testing"

	gogram "github.com/shamilhabeebnelli/go-gram"
)

func roundTrip(t *testing.T, s interface{ ToObject() *gogram.Object }) *gogram.Object {
	t.Helper()
	o := s.ToObject()
	data, err := gogram.Marshal(o)
	if err != nil {
		t.Fatalf("marshal %s: %v", o.Name, err)
	}
	back, err := gogram.Unmarshal(data)
	if err != nil {
		t.Fatalf("unmarshal %s: %v", o.Name, err)
	}
	if back.Name != o.Name {
		t.Fatalf("name changed: %s -> %s", o.Name, back.Name)
	}
	return back
}

func TestPeerUserRoundTrip(t *testing.T) {
	in := &PeerUser{UserID: 987654321}
	out := PeerUserFromObject(roundTrip(t, in))
	if out == nil || out.UserID != in.UserID {
		t.Fatalf("got %+v", out)
	}
}

func TestInputPeerUserRoundTrip(t *testing.T) {
	in := &InputPeerUser{UserID: 42, AccessHash: -123456789}
	out := InputPeerUserFromObject(roundTrip(t, in))
	if out == nil || out.UserID != 42 || out.AccessHash != -123456789 {
		t.Fatalf("got %+v", out)
	}
}

func TestNestedKeyboardRoundTrip(t *testing.T) {
	hint := "pick one"
	in := &ReplyKeyboardMarkup{
		Resize: true,
		Rows: []KeyboardButtonRowClass{
			&KeyboardButtonRow{Buttons: []KeyboardButtonClass{&KeyboardButton{Text: "yes"}, &KeyboardButton{Text: "no"}}},
			&KeyboardButtonRow{Buttons: []KeyboardButtonClass{&KeyboardButton{Text: "maybe"}}},
		},
		Placeholder: &hint,
	}
	back := roundTrip(t, in)
	out, ok := ReplyMarkupClassFromAny(back).(*ReplyKeyboardMarkup)
	if !ok || out == nil {
		t.Fatalf("class dispatch failed: %T", FromObject(back))
	}
	if !out.Resize || out.SingleUse {
		t.Fatal("flag bits wrong")
	}
	if out.Placeholder == nil || *out.Placeholder != hint {
		t.Fatalf("optional string lost: %+v", out.Placeholder)
	}
	if len(out.Rows) != 2 {
		t.Fatalf("rows lost: %+v", out.Rows)
	}
	row0, ok := out.Rows[0].(*KeyboardButtonRow)
	if !ok || len(row0.Buttons) != 2 {
		t.Fatalf("row0 wrong: %+v", out.Rows[0])
	}
	b, ok := row0.Buttons[1].(*KeyboardButton)
	if !ok || b.Text != "no" {
		t.Fatalf("button wrong: %+v", row0.Buttons[1])
	}
}

func TestFromObjectUnknown(t *testing.T) {
	if FromObject(nil) != nil {
		t.Fatal("nil should map to nil")
	}
}

func TestMethodRequestShape(t *testing.T) {
	r := &MessagesSendMessage{}
	_ = r.ToObject // compiles: request structs expose ToObject
}
