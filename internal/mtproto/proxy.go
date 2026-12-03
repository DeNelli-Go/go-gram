package mtproto

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"strconv"
)

// dialVia connects to addr, optionally through a SOCKS5 proxy given as a URL
// (socks5://[user:pass@]host:port).
func dialVia(ctx context.Context, addr, proxy string) (net.Conn, error) {
	if proxy == "" {
		var d net.Dialer
		return d.DialContext(ctx, "tcp", addr)
	}
	u, err := url.Parse(proxy)
	if err != nil {
		return nil, fmt.Errorf("gogram: bad proxy URL: %w", err)
	}
	if u.Scheme != "socks5" {
		return nil, fmt.Errorf("gogram: unsupported proxy scheme %q (want socks5)", u.Scheme)
	}
	var d net.Dialer
	c, err := d.DialContext(ctx, "tcp", u.Host)
	if err != nil {
		return nil, err
	}
	if err := socks5Handshake(c, u, addr); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

// socks5Handshake runs the SOCKS5 greeting, optional username/password auth,
// and the CONNECT request for addr on c (RFC 1928/1929).
func socks5Handshake(c net.Conn, u *url.URL, addr string) error {
	greet := []byte{0x05, 0x01, 0x00}
	user, hasAuth := "", false
	pass := ""
	if u.User != nil {
		user = u.User.Username()
		pass, _ = u.User.Password()
		hasAuth = true
		greet = []byte{0x05, 0x02, 0x00, 0x02}
	}
	if _, err := c.Write(greet); err != nil {
		return err
	}
	buf := make([]byte, 2)
	if _, err := io.ReadFull(c, buf); err != nil {
		return err
	}
	if buf[0] != 0x05 {
		return errors.New("gogram: proxy is not SOCKS5")
	}
	switch buf[1] {
	case 0x00:
	case 0x02:
		if !hasAuth {
			return errors.New("gogram: proxy requires a username and password")
		}
		if len(user) > 255 || len(pass) > 255 {
			return errors.New("gogram: proxy credentials too long")
		}
		req := append([]byte{0x01, byte(len(user))}, user...)
		req = append(req, byte(len(pass)))
		req = append(req, pass...)
		if _, err := c.Write(req); err != nil {
			return err
		}
		if _, err := io.ReadFull(c, buf); err != nil {
			return err
		}
		if buf[1] != 0x00 {
			return errors.New("gogram: proxy authentication failed")
		}
	default:
		return fmt.Errorf("gogram: proxy offers no usable auth method (0x%02x)", buf[1])
	}
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return fmt.Errorf("gogram: bad port in %q", addr)
	}
	req := []byte{0x05, 0x01, 0x00}
	if ip := net.ParseIP(host); ip != nil {
		if v4 := ip.To4(); v4 != nil {
			req = append(req, 0x01)
			req = append(req, v4...)
		} else {
			req = append(req, 0x04)
			req = append(req, ip.To16()...)
		}
	} else {
		if len(host) > 255 {
			return errors.New("gogram: host name too long")
		}
		req = append(req, 0x03, byte(len(host)))
		req = append(req, host...)
	}
	req = binary.BigEndian.AppendUint16(req, uint16(port))
	if _, err := c.Write(req); err != nil {
		return err
	}
	head := make([]byte, 4)
	if _, err := io.ReadFull(c, head); err != nil {
		return err
	}
	if head[1] != 0x00 {
		return fmt.Errorf("gogram: proxy connect failed (code 0x%02x)", head[1])
	}
	skip := 0
	switch head[3] {
	case 0x01:
		skip = 4
	case 0x04:
		skip = 16
	case 0x03:
		l := make([]byte, 1)
		if _, err := io.ReadFull(c, l); err != nil {
			return err
		}
		skip = int(l[0])
	}
	rest := make([]byte, skip+2)
	_, err = io.ReadFull(c, rest)
	return err
}
