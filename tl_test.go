package gogram

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"testing"
)

func TestSchemaLoaded(t *testing.T) {
	if len(byID) < 1500 || len(methByName) < 700 {
		t.Fatalf("schema too small: %d ctors, %d methods", len(byID), len(methByName))
	}
	for _, m := range []string{"messages.sendMessage", "auth.sendCode", "auth.signIn", "ping", "req_pq_multi", "invokeWithLayer", "initConnection"} {
		if _, ok := methByName[m]; !ok {
			t.Errorf("method %s missing", m)
		}
	}
}

func TestKnownConstructorIDs(t *testing.T) {
	// ids published in the MTProto documentation
	cases := map[string]uint32{"req_pq_multi": 0xbe7e8ef1, "req_DH_params": 0xd712e4be, "set_client_DH_params": 0xf5045f1f, "ping": 0x7abe77ec}
	for n, id := range cases {
		c, err := lookup(n)
		if err != nil || c.id != id {
			t.Errorf("%s: got %v %v, want %08x", n, c, err, id)
		}
	}
	for n, id := range map[string]uint32{"resPQ": 0x05162463, "server_DH_inner_data": 0xb5890dba, "dh_gen_ok": 0x3bcbf734} {
		c := ctorByName[n]
		if c == nil || c.id != id {
			t.Errorf("%s id wrong", n)
		}
	}
}

func TestStringEncoding(t *testing.T) {
	var b bytes.Buffer
	putBytes(&b, []byte("abc"))
	if hex.EncodeToString(b.Bytes()) != "03616263" {
		t.Fatalf("short string: %x", b.Bytes())
	}
	b.Reset()
	long := bytes.Repeat([]byte{7}, 300)
	putBytes(&b, long)
	if b.Len() != 4+300+0 || b.Bytes()[0] != 254 || b.Bytes()[1] != 0x2c || b.Bytes()[2] != 1 {
		t.Fatalf("long string header: %x len %d", b.Bytes()[:4], b.Len())
	}
	r := &reader{b: b.Bytes()}
	got, err := r.bytes()
	if err != nil || !bytes.Equal(got, long) {
		t.Fatal("long string round trip failed", err)
	}
}

func TestPingWireFormat(t *testing.T) {
	raw, err := Marshal(TL("ping", "ping_id", int64(0x1122334455667788)))
	if err != nil {
		t.Fatal(err)
	}
	if hex.EncodeToString(raw) != "ec77be7a8877665544332211" {
		t.Fatalf("ping bytes %x", raw)
	}
}

func TestFlagsRoundTrip(t *testing.T) {
	msg := TL("messages.sendMessage",
		"peer", TL("inputPeerSelf"), "message", "hello", "random_id", int64(42),
		"silent", true, "no_webpage", false, "schedule_date", 1700000000)
	raw, err := Marshal(msg)
	if err != nil {
		t.Fatal(err)
	}
	// flags: silent=bit5, schedule_date=bit10; no_webpage false so bit1 clear
	flags := binary.LittleEndian.Uint32(raw[4:8])
	if flags != 1<<5|1<<10 {
		t.Fatalf("flags = %b", flags)
	}
	// responses decode through the constructor table: build a message object and read it back
	m := TL("message", "id", 7, "peer_id", TL("peerUser", "user_id", int64(99)), "date", 123, "message", "hi there", "out", true,
		"from_id", TL("peerUser", "user_id", int64(5)))
	m.Fields["flags2"] = nil
	raw, err = Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	back, err := Unmarshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	if back.Str("message") != "hi there" || back.Int("id") != 7 || !back.Bool("out") || back.Obj("peer_id").Int("user_id") != 99 || back.Obj("from_id").Int("user_id") != 5 {
		t.Fatalf("round trip lost data: %v", back)
	}
	if back.Get("media") != nil {
		t.Fatal("absent flag field should stay nil")
	}
}

func TestVectorsAndBool(t *testing.T) {
	raw, err := Marshal(TL("msgs_ack", "msg_ids", []int64{1, 2, 3}))
	if err != nil {
		t.Fatal(err)
	}
	o, err := Unmarshal(raw)
	if err != nil || len(o.List("msg_ids")) != 3 || o.List("msg_ids")[2].(int64) != 3 {
		t.Fatalf("vector round trip: %v %v", o, err)
	}
	v, err := UnmarshalAs(append([]byte{0x15, 0xc4, 0xb5, 0x1c, 1, 0, 0, 0}, 0xb5, 0x75, 0x72, 0x99), "Vector<Bool>")
	if err != nil || !v.([]any)[0].(bool) {
		t.Fatalf("Vector<Bool>: %v %v", v, err)
	}
}

func TestEveryConstructorWithOnlyPrimitiveFieldsRoundTrips(t *testing.T) {
	n := 0
	for _, c := range byID {
		o := TL(c.name)
		ok := true
		for _, p := range c.params {
			if p.typ == "#" || p.field != "" {
				continue
			}
			switch p.typ {
			case "int":
				o.Fields[p.name] = int32(3)
			case "long":
				o.Fields[p.name] = int64(-9)
			case "string", "bytes":
				o.Fields[p.name] = "xyz"
			case "double":
				o.Fields[p.name] = 1.5
			case "Bool":
				o.Fields[p.name] = true
			case "int128":
				o.Fields[p.name] = bytes.Repeat([]byte{1}, 16)
			case "int256":
				o.Fields[p.name] = bytes.Repeat([]byte{2}, 32)
			default:
				ok = false
			}
		}
		if !ok || c.name == "boolTrue" || c.name == "boolFalse" || c.name == "gzip_packed" || c.name == "vector" {
			continue
		}
		raw, err := Marshal(o)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		back, err := Unmarshal(raw)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if back.Name != c.name {
			t.Fatalf("%s came back as %s", c.name, back.Name)
		}
		n++
	}
	if n < 300 {
		t.Fatalf("only %d constructors exercised", n)
	}
	t.Logf("round-tripped %d constructors", n)
}
