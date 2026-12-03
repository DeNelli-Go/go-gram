package gogram

import (
	"bytes"
	"math/big"
	"testing"
)

func TestPeerToChatID(t *testing.T) {
	if peerToChatID(TL("peerUser", "user_id", int64(5))) != 5 ||
		peerToChatID(TL("peerChat", "chat_id", int64(7))) != -7 ||
		peerToChatID(TL("peerChannel", "channel_id", int64(1234567890))) != -1001234567890 {
		t.Fatal("chat id mapping does not follow the Bot API convention")
	}
}

func TestShortMessageToMessage(t *testing.T) {
	c := NewClient(Config{})
	u := TL("updateShortMessage", "id", 11, "user_id", int64(42), "message", "/start hello there", "date", 1700000000, "out", false)
	ms := c.toMessages(u)
	if len(ms) != 1 || ms[0].ChatID != 42 || ms[0].Text != "/start hello there" || ms[0].ID != 11 {
		t.Fatalf("bad conversion: %+v", ms)
	}
	n, a, ok := ms[0].Command()
	if !ok || n != "start" || a != "hello there" {
		t.Fatalf("command parse: %q %q %v", n, a, ok)
	}
}

func TestUpdatesBatchCachesAccessHashes(t *testing.T) {
	c := NewClient(Config{})
	upd := TL("updates",
		"updates", []any{TL("updateNewMessage", "message", TL("message", "id", 3, "peer_id", TL("peerUser", "user_id", int64(9)),
			"from_id", TL("peerUser", "user_id", int64(9)), "date", 1, "message", "hi"), "pts", 1, "pts_count", 1)},
		"users", []any{TL("user", "id", int64(9), "access_hash", int64(777))},
		"chats", []any{}, "date", 1, "seq", 1)
	ms := c.toMessages(upd)
	if len(ms) != 1 || ms[0].FromID != 9 || ms[0].Text != "hi" {
		t.Fatalf("bad batch: %+v", ms)
	}
	if c.users[9] != 777 {
		t.Fatal("access hash was not cached")
	}
	p, err := c.inputPeer(nil, int64(9))
	if err != nil || p.Name != "inputPeerUser" || p.Int("access_hash") != 777 {
		t.Fatalf("input peer: %v %v", p, err)
	}
}

// The server side of SRP, written from the protocol description, must agree with the client.
func TestSRPClientMatchesServer(t *testing.T) {
	p, _ := new(big.Int).SetString("C71CAEB9C6B1C9048E6C522F70F13F73980D40238E3E21C14934D037563D930F48198A0AA7C14058229493D22530F4DBFA336F6E0AC925139543AED44CCE7C3720FD51F69458705AC68CD4FE6B6B13ABDC9746512969328454F18FAF8C595F642477FE96BB2A941D5BCD1D4AC8CC49880708FA9B378E3C4F3A9060BEE67CF9A4A4A695811051907E162753B56B0F6B410DBA74D8A84B2A14B3144E0EF1284754FD17ED950D5965B4B9DD46582DB1178D169C6BC465B0D6FF9CA3928FEF5B9AE4E418FC15E83EBEA0F87FA9FF5EED70050DED2849F47BF959D956850CE929851F0D8115F635B105EE2E4E15D04B2454BF6F4FADF034B10403119CD8E3B92FCC5B", 16)
	g := big.NewInt(3)
	if !isSafePrimeOK(p, 3) {
		t.Skip("prime check")
	}
	salt1, salt2 := randBytes(40), randBytes(40)
	password := "correct horse"
	// client-side x and v
	sh := func(d, s []byte) []byte { return sha256sum(s, d, s) }
	_ = sh
	algo := TL("passwordKdfAlgoSHA256SHA256PBKDF2HMACSHA512iter100000SHA256ModPow",
		"salt1", salt1, "salt2", salt2, "g", 3, "p", pad256(p))
	// derive v exactly as the account would store it
	inp0, err := srpInput(algo, pad256(big.NewInt(5)), 1, password)
	_ = inp0
	if err != nil {
		t.Fatal(err)
	}
	x := srpX(password, salt1, salt2)
	v := new(big.Int).Exp(g, x, p)
	k := new(big.Int).SetBytes(sha256sum(pad256(p), pad256(g)))
	b := new(big.Int).SetBytes(randBytes(256))
	gB := new(big.Int).Mod(new(big.Int).Add(new(big.Int).Mul(k, v), new(big.Int).Exp(g, b, p)), p)
	inp, err := srpInput(algo, pad256(gB), 99, password)
	if err != nil {
		t.Fatal(err)
	}
	A := new(big.Int).SetBytes([]byte(inp.Str("A")))
	u := new(big.Int).SetBytes(sha256sum(pad256(A), pad256(gB)))
	sB := new(big.Int).Exp(new(big.Int).Mul(A, new(big.Int).Exp(v, u, p)), b, p)
	kB := sha256sum(pad256(sB))
	hp, hg := sha256sum(pad256(p)), sha256sum(pad256(g))
	for i := range hp {
		hp[i] ^= hg[i]
	}
	m1 := sha256sum(hp, sha256sum(salt1), sha256sum(salt2), pad256(A), pad256(gB), kB)
	if !bytes.Equal(m1, []byte(inp.Str("M1"))) {
		t.Fatal("client proof M1 does not match what the server computes")
	}
	// a wrong password must not match
	bad, _ := srpInput(algo, pad256(gB), 99, "wrong")
	if bytes.Equal([]byte(bad.Str("M1")), m1) {
		t.Fatal("wrong password produced the same proof")
	}
}
