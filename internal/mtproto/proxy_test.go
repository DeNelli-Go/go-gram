package mtproto

import (
	"bufio"
	"context"
	"encoding/binary"
	"io"
	"net"
	"testing"
	"time"
)

// fakeSOCKS5 is a minimal in-process SOCKS5 server for handshake tests.
// It checks the client follows the protocol, then reports connectResult.
type fakeSOCKS5 struct {
	t             *testing.T
	ln            net.Listener
	wantAuth      bool
	user, pass    string
	authOK        bool
	connectResult byte
	gotAddr       string
}

func newFakeSOCKS5(t *testing.T, wantAuth bool, authOK bool, result byte) *fakeSOCKS5 {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeSOCKS5{t: t, ln: ln, wantAuth: wantAuth, authOK: authOK, connectResult: result, user: "u", pass: "p"}
	go f.serve()
	t.Cleanup(func() { f.ln.Close() })
	return f
}

func (f *fakeSOCKS5) serve() {
	c, err := f.ln.Accept()
	if err != nil {
		return
	}
	defer c.Close()
	r := bufio.NewReader(c)
	head := make([]byte, 2)
	if _, err := io.ReadFull(r, head); err != nil || head[0] != 0x05 {
		return
	}
	nmethods := int(head[1])
	methods := make([]byte, nmethods)
	io.ReadFull(r, methods)
	if f.wantAuth {
		c.Write([]byte{0x05, 0x02})
		ah := make([]byte, 2)
		if _, err := io.ReadFull(r, ah); err != nil || ah[0] != 0x01 {
			return
		}
		ulen := int(ah[1])
		ub := make([]byte, ulen+1)
		io.ReadFull(r, ub)
		plen := int(ub[ulen])
		pb := make([]byte, plen)
		io.ReadFull(r, pb)
		if f.authOK && string(ub[:ulen]) == f.user && string(pb) == f.pass {
			c.Write([]byte{0x01, 0x00})
		} else {
			c.Write([]byte{0x01, 0x01})
			return
		}
	} else {
		c.Write([]byte{0x05, 0x00})
	}
	req := make([]byte, 4)
	if _, err := io.ReadFull(r, req); err != nil || req[1] != 0x01 {
		return
	}
	var host string
	switch req[3] {
	case 0x01:
		b := make([]byte, 4)
		io.ReadFull(r, b)
		host = net.IP(b).String()
	case 0x03:
		l, _ := r.ReadByte()
		b := make([]byte, int(l))
		io.ReadFull(r, b)
		host = string(b)
	}
	pb := make([]byte, 2)
	io.ReadFull(r, pb)
	f.gotAddr = host + ":" + itoa(int(binary.BigEndian.Uint16(pb)))
	c.Write([]byte{0x05, f.connectResult, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
	if f.connectResult == 0 {
		time.Sleep(50 * time.Millisecond)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	d := []byte{}
	for n > 0 {
		d = append([]byte{byte('0' + n%10)}, d...)
		n /= 10
	}
	return string(d)
}

func TestSocks5NoAuth(t *testing.T) {
	f := newFakeSOCKS5(t, false, false, 0x00)
	conn, err := dialVia(context.Background(), "149.154.167.51:443", "socks5://"+f.ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	conn.Close()
	if f.gotAddr != "149.154.167.51:443" {
		t.Fatalf("proxy got connect to %q", f.gotAddr)
	}
}

func TestSocks5Auth(t *testing.T) {
	f := newFakeSOCKS5(t, true, true, 0x00)
	conn, err := dialVia(context.Background(), "example.com:5222", "socks5://u:p@"+f.ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	conn.Close()
	if f.gotAddr != "example.com:5222" {
		t.Fatalf("proxy got connect to %q", f.gotAddr)
	}
}

func TestSocks5AuthRejected(t *testing.T) {
	f := newFakeSOCKS5(t, true, false, 0x00)
	if _, err := dialVia(context.Background(), "1.2.3.4:80", "socks5://u:wrong@"+f.ln.Addr().String()); err == nil {
		t.Fatal("expected auth failure")
	}
}

func TestSocks5ConnectFailed(t *testing.T) {
	f := newFakeSOCKS5(t, false, false, 0x05)
	if _, err := dialVia(context.Background(), "1.2.3.4:80", "socks5://"+f.ln.Addr().String()); err == nil {
		t.Fatal("expected connect failure")
	}
}

func TestSocks5BadScheme(t *testing.T) {
	if _, err := dialVia(context.Background(), "1.2.3.4:80", "http://127.0.0.1:8080"); err == nil {
		t.Fatal("expected scheme error")
	}
}
