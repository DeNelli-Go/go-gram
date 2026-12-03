package mtproto

import (
	"strconv"
	"strings"
	"time"

	"github.com/shamilhabeebnelli/go-gram/tl"

	"bytes"
	"context"
	"crypto/subtle"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"sync"
	"sync/atomic"
)

// bytesBuf lets crypto.go build a buffer without importing bytes twice.
type bytesBuf struct{ bytes.Buffer }

// Transport is the MTProto "intermediate" TCP framing.
type Transport struct {
	c  net.Conn
	mu sync.Mutex
}

func DialTransport(ctx context.Context, addr, proxy string) (*Transport, error) {
	c, err := dialVia(ctx, addr, proxy)
	if err != nil {
		return nil, err
	}
	if _, err := c.Write([]byte{0xee, 0xee, 0xee, 0xee}); err != nil {
		c.Close()
		return nil, err
	}
	return &Transport{c: c}, nil
}

func (t *Transport) send(p []byte) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	buf := make([]byte, 4+len(p))
	binary.LittleEndian.PutUint32(buf, uint32(len(p)))
	copy(buf[4:], p)
	_, err := t.c.Write(buf)
	return err
}

// TransportError is a 4-byte negative error code sent by the server instead of a frame (for example -404).
type TransportError int32

func (e TransportError) Error() string { return fmt.Sprintf("gogram: Transport error %d", int32(e)) }

func (t *Transport) recv() ([]byte, error) {
	var h [4]byte
	if _, err := io.ReadFull(t.c, h[:]); err != nil {
		return nil, err
	}
	n := binary.LittleEndian.Uint32(h[:])
	if n&0x80000000 != 0 { // quick ack token, nothing to do
		return t.recv()
	}
	if n > 1<<24 {
		return nil, fmt.Errorf("gogram: frame too large (%d)", n)
	}
	p := make([]byte, n)
	if _, err := io.ReadFull(t.c, p); err != nil {
		return nil, err
	}
	if n == 4 {
		return nil, TransportError(int32(binary.LittleEndian.Uint32(p)))
	}
	return p, nil
}

// Close shuts the connection.
func (t *Transport) Close() error { return t.c.Close() }

// MsgIDs hands out increasing message ids aligned to server time.
type MsgIDs struct {
	mu     sync.Mutex
	last   int64
	offset int64 // server time minus local time, seconds
}

// NewMsgIDs returns a message id generator seeded from the local clock.
func NewMsgIDs() *MsgIDs { return &MsgIDs{} }

func (m *MsgIDs) next() int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	sec := now.Unix() + m.offset
	id := (sec << 32) | int64(now.Nanosecond()/1000*4294)&^3
	id &^= 3
	if id <= m.last {
		id = m.last + 4
	}
	m.last = id
	return id
}

func (m *MsgIDs) setOffset(serverTime int64) {
	m.mu.Lock()
	m.offset = serverTime - time.Now().Unix()
	m.mu.Unlock()
}

// ---- unencrypted exchange: authorization key generation ----

func plainCall(t *Transport, ids *MsgIDs, body []byte) ([]byte, error) {
	var b bytes.Buffer
	b.Write(make([]byte, 8))
	binary.Write(&b, binary.LittleEndian, ids.next())
	binary.Write(&b, binary.LittleEndian, uint32(len(body)))
	b.Write(body)
	if err := t.send(b.Bytes()); err != nil {
		return nil, err
	}
	p, err := t.recv()
	if err != nil {
		return nil, err
	}
	if len(p) < 20 {
		return nil, errors.New("gogram: short plain reply")
	}
	n := binary.LittleEndian.Uint32(p[16:20])
	if int(n) > len(p)-20 {
		return nil, errors.New("gogram: bad plain reply length")
	}
	return p[20 : 20+n], nil
}

// AuthResult is the outcome of the key exchange.
type AuthResult struct {
	Key        [256]byte
	Salt       int64
	TimeOffset int64
}

// IsSafePrimeOK checks Telegram's DH prime and generator.
func IsSafePrimeOK(p *big.Int, g int64) bool { return isSafePrimeOK(p, g) }

func isSafePrimeOK(p *big.Int, g int64) bool {
	if p.BitLen() != 2048 || !p.ProbablyPrime(20) {
		return false
	}
	q := new(big.Int).Rsh(new(big.Int).Sub(p, big.NewInt(1)), 1)
	if !q.ProbablyPrime(20) {
		return false
	}
	m := func(n int64) int64 { return new(big.Int).Mod(p, big.NewInt(n)).Int64() }
	switch g {
	case 2:
		return m(8) == 7
	case 3:
		return m(3) == 2
	case 4:
		return true
	case 5:
		return m(5) == 1 || m(5) == 4
	case 6:
		return m(24) == 19 || m(24) == 23
	case 7:
		r := m(7)
		return r == 3 || r == 5 || r == 6
	}
	return false
}

// generateAuthKey runs the MTProto 2.0 Diffie-Hellman exchange. dcID has 10000 added by the caller for test servers.
func GenerateAuthKey(ctx context.Context, t *Transport, ids *MsgIDs, dcID int) (*AuthResult, error) {
	nonce := randBytes(16)
	req, _ := tl.Marshal(tl.TL("req_pq_multi", "nonce", nonce))
	raw, err := plainCall(t, ids, req)
	if err != nil {
		return nil, err
	}
	res, err := tl.Unmarshal(raw)
	if err != nil {
		return nil, err
	}
	if res.Name != "resPQ" || !bytes.Equal(res.Get("nonce").([]byte), nonce) {
		return nil, fmt.Errorf("gogram: unexpected reply %s to req_pq_multi", res.Name)
	}
	serverNonce := res.Get("server_nonce").([]byte)
	pqBytes := []byte(res.Str("pq"))
	pq := new(big.Int).SetBytes(pqBytes)
	if !pq.IsUint64() {
		return nil, errors.New("gogram: pq too large")
	}
	p, q, err := factorize(pq.Uint64())
	if err != nil {
		return nil, err
	}
	var key *serverKey
	keys := loadServerKeys()
	for _, fp := range res.List("server_public_key_fingerprints") {
		for i := range keys {
			if keys[i].fingerprint == fp.(int64) {
				key = &keys[i]
			}
		}
	}
	if key == nil {
		return nil, errors.New("gogram: server offered no known RSA key")
	}
	newNonce := randBytes(32)
	inner, err := tl.Marshal(tl.TL("p_q_inner_data_dc",
		"pq", pqBytes, "p", beBytes(p), "q", beBytes(q),
		"nonce", nonce, "server_nonce", serverNonce, "new_nonce", newNonce, "dc", dcID))
	if err != nil {
		return nil, err
	}
	var enc []byte
	if key.legacy {
		enc, err = rsaOld(inner, key.pub)
	} else {
		enc, err = rsaPad(inner, key.pub)
	}
	if err != nil {
		return nil, err
	}
	req, err = tl.Marshal(tl.TL("req_DH_params", "nonce", nonce, "server_nonce", serverNonce,
		"p", beBytes(p), "q", beBytes(q), "public_key_fingerprint", key.fingerprint, "encrypted_data", enc))
	if err != nil {
		return nil, err
	}
	raw, err = plainCall(t, ids, req)
	if err != nil {
		return nil, err
	}
	dh, err := tl.Unmarshal(raw)
	if err != nil {
		return nil, err
	}
	if dh.Name != "server_DH_params_ok" {
		return nil, fmt.Errorf("gogram: key exchange refused: %s", dh.Name)
	}
	tmpKey := append(sha1sum(newNonce, serverNonce), sha1sum(serverNonce, newNonce)[:12]...)
	tmpIV := append(append(sha1sum(serverNonce, newNonce)[12:20], sha1sum(newNonce, newNonce)...), newNonce[:4]...)
	dec, err := aesIGE(tmpKey, tmpIV, []byte(dh.Str("encrypted_answer")), false)
	if err != nil {
		return nil, err
	}
	rd := tl.NewDecoder(dec[20:])
	ansV, err := rd.Object()
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(sha1sum(dec[20:20+rd.Offset()]), dec[:20]) {
		return nil, errors.New("gogram: server answer hash mismatch")
	}
	ans := ansV.(*tl.Object)
	if ans.Name != "server_DH_inner_data" || !bytes.Equal(ans.Get("nonce").([]byte), nonce) ||
		!bytes.Equal(ans.Get("server_nonce").([]byte), serverNonce) {
		return nil, errors.New("gogram: bad server_DH_inner_data")
	}
	g := ans.Int("g")
	dhPrime := new(big.Int).SetBytes([]byte(ans.Str("dh_prime")))
	ga := new(big.Int).SetBytes([]byte(ans.Str("g_a")))
	if !isSafePrimeOK(dhPrime, g) {
		return nil, errors.New("gogram: server DH prime failed checks")
	}
	one := big.NewInt(1)
	lim := new(big.Int).Lsh(one, 2048-64)
	if ga.Cmp(lim) <= 0 || ga.Cmp(new(big.Int).Sub(dhPrime, lim)) >= 0 {
		return nil, errors.New("gogram: g_a out of range")
	}
	ids.setOffset(ans.Int("server_time"))

	b := new(big.Int).SetBytes(randBytes(256))
	gb := new(big.Int).Exp(big.NewInt(g), b, dhPrime)
	if gb.Cmp(lim) <= 0 || gb.Cmp(new(big.Int).Sub(dhPrime, lim)) >= 0 {
		return nil, errors.New("gogram: g_b out of range")
	}
	cd, _ := tl.Marshal(tl.TL("client_DH_inner_data", "nonce", nonce, "server_nonce", serverNonce,
		"retry_id", int64(0), "g_b", gb.Bytes()))
	cdh := append(sha1sum(cd), cd...)
	if pad := (16 - len(cdh)%16) % 16; pad > 0 {
		cdh = append(cdh, randBytes(pad)...)
	}
	encC, err := aesIGE(tmpKey, tmpIV, cdh, true)
	if err != nil {
		return nil, err
	}
	req, _ = tl.Marshal(tl.TL("set_client_DH_params", "nonce", nonce, "server_nonce", serverNonce, "encrypted_data", encC))
	raw, err = plainCall(t, ids, req)
	if err != nil {
		return nil, err
	}
	fin, err := tl.Unmarshal(raw)
	if err != nil {
		return nil, err
	}
	var out AuthResult
	new(big.Int).Exp(ga, b, dhPrime).FillBytes(out.Key[:])
	h := sha1sum(out.Key[:])
	if fin.Name != "dh_gen_ok" {
		return nil, fmt.Errorf("gogram: key exchange ended with %s", fin.Name)
	}
	want := sha1sum(newNonce, []byte{1}, h[:8])[4:]
	if !bytes.Equal(fin.Get("new_nonce_hash1").([]byte), want) {
		return nil, errors.New("gogram: new_nonce_hash1 mismatch")
	}
	out.Salt = int64(binary.LittleEndian.Uint64(newNonce[:8]) ^ binary.LittleEndian.Uint64(serverNonce[:8]))
	out.TimeOffset = ids.offset
	return &out, nil
}

// ---- encrypted session ----

// RPCError is an error answer from Telegram, such as FLOOD_WAIT_5.
type RPCError struct {
	Code    int
	Message string
}

func (e *RPCError) Error() string { return fmt.Sprintf("telegram rpc error %d: %s", e.Code, e.Message) }

// FloodWait returns the wait a FLOOD_WAIT_n error asks for, or 0.
func (e *RPCError) FloodWait() time.Duration {
	if strings.HasPrefix(e.Message, "FLOOD_WAIT_") {
		if n, err := strconv.Atoi(strings.TrimPrefix(e.Message, "FLOOD_WAIT_")); err == nil {
			return time.Duration(n) * time.Second
		}
	}
	return 0
}

type result struct {
	val any
	err error
}

type pending struct {
	body    []byte
	retType string
	content bool
	ch      chan result
	msgID   int64
}

// Session is one encrypted MTProto connection to a data center.
type Session struct {
	t       *Transport
	ids     *MsgIDs
	authKey [256]byte
	keyID   []byte
	session []byte

	mu       sync.Mutex
	salt     int64
	seq      int32
	pend     map[int64]*pending
	acks     []int64
	closed   bool
	closeErr error

	// Updates receives every server-pushed object that is not an answer to a request.
	Updates chan *tl.Object
	done    chan struct{}
	pings   atomic.Int64
}

// NewSession wraps an existing connection and key.
func NewSession(t *Transport, ids *MsgIDs, key [256]byte, salt int64) *Session {
	k := sha1sum(key[:])
	s := &Session{
		t: t, ids: ids, authKey: key, keyID: k[12:20], session: randBytes(8), salt: salt,
		pend: map[int64]*pending{}, Updates: make(chan *tl.Object, 256), done: make(chan struct{}),
	}
	go s.readLoop()
	return s
}

func (s *Session) Done() <-chan struct{} { return s.done }

func (s *Session) Err() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closeErr
}

func (s *Session) Close() { s.fail(errors.New("gogram: session closed")) }

func (s *Session) fail(err error) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	s.closeErr = err
	p := s.pend
	s.pend = map[int64]*pending{}
	s.mu.Unlock()
	s.t.Close()
	for _, x := range p {
		x.ch <- result{err: err}
	}
	close(s.done)
}

func (s *Session) encrypt(msgID int64, seq int32, body []byte) []byte {
	var pl bytes.Buffer
	binary.Write(&pl, binary.LittleEndian, s.salt)
	pl.Write(s.session)
	binary.Write(&pl, binary.LittleEndian, msgID)
	binary.Write(&pl, binary.LittleEndian, seq)
	binary.Write(&pl, binary.LittleEndian, uint32(len(body)))
	pl.Write(body)
	pad := 12 + int(randBytes(1)[0])%16
	for (pl.Len()+pad)%16 != 0 {
		pad++
	}
	pl.Write(randBytes(pad))
	plain := pl.Bytes()
	msgKey := sha256sum(s.authKey[88:120], plain)[8:24]
	key, iv := deriveKeyIV(s.authKey[:], msgKey, 0)
	enc, _ := aesIGE(key, append(iv[:0:0], iv...), plain, true)
	return append(append(append([]byte(nil), s.keyID...), msgKey...), enc...)
}

func (s *Session) writeMsg(body []byte, content bool) (int64, error) {
	s.mu.Lock()
	id := s.ids.next()
	seq := s.seq * 2
	if content {
		seq++
		s.seq++
	}
	s.mu.Unlock()
	return id, s.t.send(s.encrypt(id, seq, body))
}

func (s *Session) send(p *pending) error {
	id, err := s.writeMsgPending(p)
	_ = id
	return err
}

func (s *Session) writeMsgPending(p *pending) (int64, error) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return 0, s.closeErr
	}
	id := s.ids.next()
	seq := s.seq * 2
	if p.content {
		seq++
		s.seq++
	}
	p.msgID = id
	s.pend[id] = p
	frame := s.encrypt(id, seq, p.body)
	s.mu.Unlock()
	return id, s.t.send(frame)
}

// Call sends a request and waits for its answer. retType is the TL type of the result (for decoding).
func (s *Session) Call(ctx context.Context, body []byte, retType string) (any, error) {
	p := &pending{body: body, retType: retType, content: true, ch: make(chan result, 1)}
	if _, err := s.writeMsgPending(p); err != nil {
		return nil, err
	}
	select {
	case r := <-p.ch:
		return r.val, r.err
	case <-ctx.Done():
		s.mu.Lock()
		delete(s.pend, p.msgID)
		s.mu.Unlock()
		return nil, ctx.Err()
	case <-s.done:
		return nil, s.Err()
	}
}

func (s *Session) readLoop() {
	for {
		frame, err := s.t.recv()
		if err != nil {
			s.fail(err)
			return
		}
		if err := s.handleFrame(frame); err != nil {
			s.fail(err)
			return
		}
	}
}

func (s *Session) handleFrame(f []byte) error {
	if len(f) < 8+16+32 {
		return errors.New("gogram: short encrypted frame")
	}
	if subtle.ConstantTimeCompare(f[:8], s.keyID) != 1 {
		return errors.New("gogram: auth key id mismatch")
	}
	msgKey := f[8:24]
	key, iv := deriveKeyIV(s.authKey[:], msgKey, 8)
	plain, err := aesIGE(key, iv, f[24:], false)
	if err != nil {
		return err
	}
	if subtle.ConstantTimeCompare(sha256sum(s.authKey[96:128], plain)[8:24], msgKey) != 1 {
		return errors.New("gogram: msg_key mismatch")
	}
	if !bytes.Equal(plain[8:16], s.session) {
		return nil // another session's message
	}
	msgID := int64(binary.LittleEndian.Uint64(plain[16:24]))
	seq := int32(binary.LittleEndian.Uint32(plain[24:28]))
	n := int(binary.LittleEndian.Uint32(plain[28:32]))
	if n < 0 || 32+n > len(plain) {
		return errors.New("gogram: bad inner length")
	}
	s.handleBody(msgID, seq, plain[32:32+n])
	s.flushAcks()
	return nil
}

const (
	idContainer   = 0x73f1f8dc
	idRPCResult   = 0xf35c6d01
	idRPCError    = 0x2144ca19
	idPong        = 0x347773c5
	idBadSalt     = 0xedab447b
	idBadMsg      = 0xa7eff811
	idNewSession  = 0x9ec20908
	idMsgsAck     = 0x62d6b459
	idFutureSalts = 0xae500895
)

func (s *Session) handleBody(msgID int64, seq int32, b []byte) {
	if len(b) < 4 {
		return
	}
	if seq&1 == 1 {
		s.mu.Lock()
		s.acks = append(s.acks, msgID)
		s.mu.Unlock()
	}
	id := binary.LittleEndian.Uint32(b)
	switch id {
	case idContainer:
		r := tl.NewDecoder(b[4:])
		cnt, err := r.Uint32()
		if err != nil {
			return
		}
		for i := uint32(0); i < cnt; i++ {
			h, err := r.Take(16)
			if err != nil {
				return
			}
			mid := int64(binary.LittleEndian.Uint64(h[:8]))
			sq := int32(binary.LittleEndian.Uint32(h[8:12]))
			ln := int(binary.LittleEndian.Uint32(h[12:16]))
			body, err := r.Take(ln)
			if err != nil {
				return
			}
			s.handleBody(mid, sq, body)
		}
	case tl.IDGzip:
		o, err := tl.NewDecoder(b).Object()
		_ = o
		if err == nil {
			// re-handle decompressed payload generically
			r := tl.NewDecoder(b[4:])
			z, _ := r.Bytes()
			if raw, err := tl.Gunzip(z); err == nil {
				s.handleBody(msgID, seq&^1, raw)
			}
		}
	case idRPCResult:
		if len(b) < 12 {
			return
		}
		req := int64(binary.LittleEndian.Uint64(b[4:12]))
		s.resolveRPC(req, b[12:])
	case idPong:
		if o, err := tl.Unmarshal(b); err == nil {
			s.resolve(o.Int("msg_id"), result{val: o})
		}
	case idFutureSalts:
		if o, err := tl.Unmarshal(b); err == nil {
			s.resolve(o.Int("req_msg_id"), result{val: o})
		}
	case idBadSalt:
		o, err := tl.Unmarshal(b)
		if err != nil {
			return
		}
		s.mu.Lock()
		s.salt = o.Int("new_server_salt")
		p := s.pend[o.Int("bad_msg_id")]
		delete(s.pend, o.Int("bad_msg_id"))
		s.mu.Unlock()
		if p != nil {
			go s.resend(p)
		}
	case idBadMsg:
		o, err := tl.Unmarshal(b)
		if err != nil {
			return
		}
		code := o.Int("error_code")
		bad := o.Int("bad_msg_id")
		s.mu.Lock()
		p := s.pend[bad]
		delete(s.pend, bad)
		s.mu.Unlock()
		if code == 16 || code == 17 {
			s.ids.setOffset(msgID >> 32)
		}
		if p != nil {
			if code == 16 || code == 17 || code == 48 {
				go s.resend(p)
			} else {
				p.ch <- result{err: fmt.Errorf("gogram: bad_msg_notification code %d", code)}
			}
		}
	case idNewSession:
		if o, err := tl.Unmarshal(b); err == nil {
			s.mu.Lock()
			s.salt = o.Int("server_salt")
			s.mu.Unlock()
		}
	case idMsgsAck:
		// nothing to do
	default:
		if o, err := tl.Unmarshal(b); err == nil {
			select {
			case s.Updates <- o:
			default: // consumer too slow: drop rather than block the reader
			}
		}
	}
}

func (s *Session) resend(p *pending) {
	if _, err := s.writeMsgPending(p); err != nil {
		p.ch <- result{err: err}
	}
}

func (s *Session) resolve(id int64, r result) {
	s.mu.Lock()
	p := s.pend[id]
	delete(s.pend, id)
	s.mu.Unlock()
	if p != nil {
		p.ch <- r
	}
}

func (s *Session) resolveRPC(req int64, body []byte) {
	s.mu.Lock()
	p := s.pend[req]
	s.mu.Unlock()
	if p == nil {
		return
	}
	r := decodeResult(body, p.retType)
	s.resolve(req, r)
}

func decodeResult(body []byte, typ string) result {
	if len(body) < 4 {
		return result{err: tl.ErrShort}
	}
	switch binary.LittleEndian.Uint32(body) {
	case idRPCError:
		r := tl.NewDecoder(body[4:])
		code, err := r.Uint32()
		if err != nil {
			return result{err: err}
		}
		msg, err := r.Bytes()
		if err != nil {
			return result{err: err}
		}
		return result{err: &RPCError{Code: int(int32(code)), Message: string(msg)}}
	case tl.IDGzip:
		r := tl.NewDecoder(body[4:])
		z, err := r.Bytes()
		if err != nil {
			return result{err: err}
		}
		raw, err := tl.Gunzip(z)
		if err != nil {
			return result{err: err}
		}
		return decodeResult(raw, typ)
	}
	v, err := tl.UnmarshalAs(body, typ)
	return result{val: v, err: err}
}

func (s *Session) flushAcks() {
	s.mu.Lock()
	ids := s.acks
	s.acks = nil
	s.mu.Unlock()
	if len(ids) == 0 {
		return
	}
	body, err := tl.Marshal(tl.TL("msgs_ack", "msg_ids", ids))
	if err != nil {
		return
	}
	s.writeMsg(body, false)
}

// Ping sends a ping and waits for the pong, returning the round trip time.
func (s *Session) Ping(ctx context.Context) (time.Duration, error) {
	id := s.pings.Add(1)
	body, _ := tl.Marshal(tl.TL("ping", "ping_id", id))
	start := time.Now()
	_, err := s.Call(ctx, body, "Pong")
	return time.Since(start), err
}
