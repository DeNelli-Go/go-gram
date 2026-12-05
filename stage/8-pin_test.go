package gogram

import "testing"

func TestPinRequests(t *testing.T) {
	p := TL("inputPeerChat", "chat_id", int64(5))
	r := pinRequest(p, 9, true, false)
	if r.Name != "messages.updatePinnedMessage" || !r.Bool("silent") || r.Bool("unpin") || r.Int("id") != 9 {
		t.Fatalf("pin: %v", r)
	}
	if u := pinRequest(p, 9, false, true); !u.Bool("unpin") || u.Bool("silent") {
		t.Fatal("unpin flags")
	}
	if s := pinnedSearchRequest(p); s.Obj("filter").Name != "inputMessagesFilterPinned" || s.Int("limit") != 1 {
		t.Fatal("search")
	}
}
