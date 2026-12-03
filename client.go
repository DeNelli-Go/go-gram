package gogram

import (
	"context"
	"crypto/pbkdf2"
	"crypto/sha512"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Production data centers (IPv4). Test servers use 149.154.167.40 with dc id + 10000.
var prodDCs = map[int]string{
	1: "149.154.175.53:443",
	2: "149.154.167.51:443",
	3: "149.154.175.100:443",
	4: "149.154.167.91:443",
	5: "91.108.56.130:443",
}

// Config holds client settings. APIID and APIHash come from https://my.telegram.org (one per developer).
type Config struct {
	APIID       int
	APIHash     string
	SessionFile string // where the auth key is stored; empty keeps it in memory only
	DC          int    // starting data center, default 2
	Test        bool   // use Telegram's test servers
	DeviceModel string
	AppVersion  string
	LangCode    string
}

type sessionData struct {
	DC      int    `json:"dc"`
	AuthKey string `json:"auth_key"`
	Salt    int64  `json:"salt"`
	UserID  int64  `json:"user_id"`
	IsBot   bool   `json:"is_bot"`
}

// Client is a Telegram client for users and bots.
type Client struct {
	cfg Config

	mu     sync.Mutex
	sess   *Session
	ids    *msgIDs
	data   sessionData
	inited bool

	cmu      sync.Mutex
	users    map[int64]int64 // user id -> access hash
	channels map[int64]int64
	handlers []func(context.Context, *Message)
	selfID   int64
}

// NewClient creates a client. Call Connect, then LoginBot or LoginUser.
func NewClient(cfg Config) *Client {
	if cfg.DC == 0 {
		cfg.DC = 2
	}
	if cfg.DeviceModel == "" {
		cfg.DeviceModel = "Go-Gram"
	}
	if cfg.AppVersion == "" {
		cfg.AppVersion = "0.1.0"
	}
	if cfg.LangCode == "" {
		cfg.LangCode = "en"
	}
	return &Client{cfg: cfg, users: map[int64]int64{}, channels: map[int64]int64{}}
}

func (c *Client) dcAddr(dc int) (string, int, error) {
	if c.cfg.Test {
		return "149.154.167.40:443", dc + 10000, nil
	}
	a, ok := prodDCs[dc]
	if !ok {
		return "", 0, fmt.Errorf("gogram: unknown data center %d", dc)
	}
	return a, dc, nil
}

func (c *Client) saveSession() {
	if c.cfg.SessionFile == "" {
		return
	}
	b, _ := json.Marshal(c.data)
	os.WriteFile(c.cfg.SessionFile, b, 0o600)
}

// Connect opens a connection, reusing the saved auth key when there is one.
func (c *Client) Connect(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.sess != nil {
		return nil
	}
	if c.cfg.SessionFile != "" {
		if b, err := os.ReadFile(c.cfg.SessionFile); err == nil {
			var d sessionData
			if json.Unmarshal(b, &d) == nil && d.AuthKey != "" {
				c.data = d
			}
		}
	}
	dc := c.cfg.DC
	if c.data.DC != 0 {
		dc = c.data.DC
	}
	return c.connectDC(ctx, dc)
}

func (c *Client) connectDC(ctx context.Context, dc int) error {
	addr, wireDC, err := c.dcAddr(dc)
	if err != nil {
		return err
	}
	tr, err := dialTransport(ctx, addr)
	if err != nil {
		return err
	}
	ids := &msgIDs{}
	var key [256]byte
	var salt int64
	if raw, err := base64.StdEncoding.DecodeString(c.data.AuthKey); err == nil && len(raw) == 256 && c.data.DC == dc {
		copy(key[:], raw)
		salt = c.data.Salt
		// resync the clock with the server by asking for the time through a fresh key is not possible;
		// a wrong clock is corrected by the server's bad_msg_notification handling.
	} else {
		res, err := generateAuthKey(ctx, tr, ids, wireDC)
		if err != nil {
			tr.close()
			return err
		}
		key, salt = res.Key, res.Salt
		c.data = sessionData{DC: dc, AuthKey: base64.StdEncoding.EncodeToString(key[:]), Salt: salt}
		c.saveSession()
	}
	if c.sess != nil {
		c.sess.Close()
	}
	c.sess = newSession(tr, ids, key, salt)
	c.ids = ids
	c.inited = false
	return nil
}

// Close disconnects.
func (c *Client) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.sess != nil {
		c.sess.Close()
		c.sess = nil
	}
}

func (e *RPCError) FloodWait() time.Duration {
	if strings.HasPrefix(e.Message, "FLOOD_WAIT_") {
		if n, err := strconv.Atoi(strings.TrimPrefix(e.Message, "FLOOD_WAIT_")); err == nil {
			return time.Duration(n) * time.Second
		}
	}
	return 0
}

func migrateDC(e *RPCError) int {
	for _, p := range []string{"PHONE_MIGRATE_", "USER_MIGRATE_", "NETWORK_MIGRATE_"} {
		if strings.HasPrefix(e.Message, p) {
			n, _ := strconv.Atoi(strings.TrimPrefix(e.Message, p))
			return n
		}
	}
	return 0
}

// Invoke calls any Telegram API method by name, for example TL("users.getUsers", "id", ...).
// The result is a *Object, a []any, or a primitive, depending on the method.
func (c *Client) Invoke(ctx context.Context, req *Object) (any, error) {
	for attempt := 0; attempt < 4; attempt++ {
		v, err := c.invokeOnce(ctx, req)
		var re *RPCError
		if errors.As(err, &re) {
			if d := re.FloodWait(); d > 0 && d <= 10*time.Second {
				select {
				case <-time.After(d + 200*time.Millisecond):
					continue
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			}
			if dc := migrateDC(re); dc != 0 {
				c.mu.Lock()
				c.data = sessionData{}
				err := c.connectDC(ctx, dc)
				c.mu.Unlock()
				if err != nil {
					return nil, err
				}
				continue
			}
		}
		if err == nil {
			c.cache(v)
		}
		return v, err
	}
	return nil, errors.New("gogram: too many retries")
}

func (c *Client) invokeOnce(ctx context.Context, req *Object) (any, error) {
	c.mu.Lock()
	s := c.sess
	needInit := !c.inited
	c.mu.Unlock()
	if s == nil {
		return nil, errors.New("gogram: not connected")
	}
	m, ok := methByName[req.Name]
	if !ok {
		return nil, fmt.Errorf("gogram: %q is not an API method", req.Name)
	}
	wire := req
	if needInit {
		wire = TL("invokeWithLayer", "layer", Layer, "query", TL("initConnection",
			"api_id", c.cfg.APIID, "device_model", c.cfg.DeviceModel, "system_version", "Go",
			"app_version", c.cfg.AppVersion, "system_lang_code", c.cfg.LangCode, "lang_pack", "",
			"lang_code", c.cfg.LangCode, "query", req))
	}
	body, err := Marshal(wire)
	if err != nil {
		return nil, err
	}
	v, err := s.Call(ctx, body, m.typ)
	if err == nil && needInit {
		c.mu.Lock()
		c.inited = true
		c.mu.Unlock()
	}
	return v, err
}

// ---- login ----

func (c *Client) afterAuth(v any) error {
	o, ok := v.(*Object)
	if !ok || o.Name != "auth.authorization" {
		name := "?"
		if ok {
			name = o.Name
		}
		return fmt.Errorf("gogram: login did not complete (%s)", name)
	}
	u := o.Obj("user")
	c.mu.Lock()
	c.data.UserID = u.Int("id")
	c.data.IsBot = u.Bool("bot")
	c.selfID = u.Int("id")
	c.saveSession()
	c.mu.Unlock()
	return nil
}

// Authorized reports whether the saved session already belongs to a logged-in account.
func (c *Client) Authorized() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.data.UserID != 0
}

// LoginBot signs in with a bot token from @BotFather (skipped when the saved session is already a bot).
func (c *Client) LoginBot(ctx context.Context, token string) error {
	if err := c.Connect(ctx); err != nil {
		return err
	}
	if c.Authorized() {
		return nil
	}
	v, err := c.Invoke(ctx, TL("auth.importBotAuthorization", "flags", 0, "api_id", c.cfg.APIID,
		"api_hash", c.cfg.APIHash, "bot_auth_token", token))
	if err != nil {
		return err
	}
	return c.afterAuth(v)
}

// LoginUser signs in a user account. code is called to get the login code Telegram sends;
// password is called only if the account has two-step verification enabled.
func (c *Client) LoginUser(ctx context.Context, phone string, code func() (string, error), password func() (string, error)) error {
	if err := c.Connect(ctx); err != nil {
		return err
	}
	if c.Authorized() {
		return nil
	}
	v, err := c.Invoke(ctx, TL("auth.sendCode", "phone_number", phone, "api_id", c.cfg.APIID,
		"api_hash", c.cfg.APIHash, "settings", TL("codeSettings")))
	if err != nil {
		return err
	}
	sent, _ := v.(*Object)
	if sent == nil || sent.Name != "auth.sentCode" {
		return fmt.Errorf("gogram: unexpected sendCode answer %v", v)
	}
	hash := sent.Str("phone_code_hash")
	cd, err := code()
	if err != nil {
		return err
	}
	v, err = c.Invoke(ctx, TL("auth.signIn", "phone_number", phone, "phone_code_hash", hash, "phone_code", strings.TrimSpace(cd)))
	var re *RPCError
	if errors.As(err, &re) && re.Message == "SESSION_PASSWORD_NEEDED" {
		if password == nil {
			return errors.New("gogram: account has two-step verification, a password callback is required")
		}
		pw, perr := password()
		if perr != nil {
			return perr
		}
		v, err = c.checkPassword(ctx, pw)
	}
	if err != nil {
		return err
	}
	if o, ok := v.(*Object); ok && o.Name == "auth.authorizationSignUpRequired" {
		return errors.New("gogram: this phone number has no Telegram account yet; sign up in an official app first")
	}
	return c.afterAuth(v)
}

func pad256(n *big.Int) []byte {
	b := make([]byte, 256)
	n.FillBytes(b)
	return b
}

// checkPassword answers Telegram's two-step verification challenge with SRP (see core.telegram.org/api/srp).
func (c *Client) checkPassword(ctx context.Context, password string) (any, error) {
	v, err := c.Invoke(ctx, TL("account.getPassword"))
	if err != nil {
		return nil, err
	}
	pw := v.(*Object)
	algo := pw.Obj("current_algo")
	if algo == nil || algo.Name != "passwordKdfAlgoSHA256SHA256PBKDF2HMACSHA512iter100000SHA256ModPow" {
		return nil, errors.New("gogram: unsupported password algorithm")
	}
	inp, err := srpInput(algo, []byte(pw.Str("srp_B")), pw.Int("srp_id"), password)
	if err != nil {
		return nil, err
	}
	return c.Invoke(ctx, TL("auth.checkPassword", "password", inp))
}

// srpX is x := PH2(password, salt1, salt2) from the SRP description.
func srpX(password string, salt1, salt2 []byte) *big.Int {
	sh := func(data, salt []byte) []byte { return sha256sum(salt, data, salt) }
	ph1 := sh(sh([]byte(password), salt1), salt2)
	pb, err := pbkdf2.Key(sha512.New, string(ph1), salt1, 100000, 64)
	if err != nil {
		panic(err)
	}
	return new(big.Int).SetBytes(sh(pb, salt2))
}

func srpInput(algo *Object, srpB []byte, srpID int64, password string) (*Object, error) {
	g := algo.Int("g")
	p := new(big.Int).SetBytes([]byte(algo.Str("p")))
	salt1, salt2 := []byte(algo.Str("salt1")), []byte(algo.Str("salt2"))
	if !isSafePrimeOK(p, g) {
		return nil, errors.New("gogram: server SRP prime failed checks")
	}
	x := srpX(password, salt1, salt2)
	gBig := big.NewInt(g)
	gB := new(big.Int).SetBytes(srpB)
	k := new(big.Int).SetBytes(sha256sum(pad256(p), pad256(gBig)))
	v := new(big.Int).Exp(gBig, x, p)
	kv := new(big.Int).Mod(new(big.Int).Mul(k, v), p)
	a := new(big.Int).SetBytes(randBytes(256))
	gA := new(big.Int).Exp(gBig, a, p)
	u := new(big.Int).SetBytes(sha256sum(pad256(gA), pad256(gB)))
	t := new(big.Int).Mod(new(big.Int).Sub(gB, kv), p)
	sA := new(big.Int).Exp(t, new(big.Int).Add(a, new(big.Int).Mul(u, x)), p)
	kA := sha256sum(pad256(sA))
	hp, hg := sha256sum(pad256(p)), sha256sum(pad256(gBig))
	for i := range hp {
		hp[i] ^= hg[i]
	}
	m1 := sha256sum(hp, sha256sum(salt1), sha256sum(salt2), pad256(gA), pad256(gB), kA)
	return TL("inputCheckPasswordSRP", "srp_id", srpID, "A", pad256(gA), "M1", m1), nil
}

// ---- peers and messages ----

func (c *Client) cache(v any) {
	switch x := v.(type) {
	case []any:
		for _, e := range x {
			c.cache(e)
		}
	case *Object:
		switch x.Name {
		case "user":
			if h, ok := x.Get("access_hash").(int64); ok {
				c.cmu.Lock()
				c.users[x.Int("id")] = h
				c.cmu.Unlock()
			}
		case "channel":
			if h, ok := x.Get("access_hash").(int64); ok {
				c.cmu.Lock()
				c.channels[x.Int("id")] = h
				c.cmu.Unlock()
			}
		}
		for _, f := range x.Fields {
			switch f.(type) {
			case *Object, []any:
				c.cache(f)
			}
		}
	}
}

const channelBase = -1000000000000

// ChatID conventions follow the Bot API: users are positive, basic groups negative, channels -100<id>.

func (c *Client) inputPeer(ctx context.Context, peer any) (*Object, error) {
	switch p := peer.(type) {
	case *Object:
		return p, nil
	case string:
		if p == "me" || p == "self" {
			return TL("inputPeerSelf"), nil
		}
		name := strings.TrimPrefix(p, "@")
		v, err := c.Invoke(ctx, TL("contacts.resolveUsername", "username", name))
		if err != nil {
			return nil, err
		}
		r := v.(*Object)
		pe := r.Obj("peer")
		switch pe.Name {
		case "peerUser":
			return c.inputPeer(ctx, pe.Int("user_id"))
		case "peerChannel":
			return c.inputPeer(ctx, channelBase-pe.Int("channel_id"))
		case "peerChat":
			return c.inputPeer(ctx, -pe.Int("chat_id"))
		}
		return nil, errors.New("gogram: cannot resolve " + p)
	case int, int32, int64:
		id, _ := toInt64(p)
		c.cmu.Lock()
		defer c.cmu.Unlock()
		switch {
		case id > 0:
			if id == c.selfID {
				return TL("inputPeerSelf"), nil
			}
			h, ok := c.users[id]
			if !ok {
				return nil, fmt.Errorf("gogram: no access hash for user %d yet (the user must have written to you or be resolved by username first)", id)
			}
			return TL("inputPeerUser", "user_id", id, "access_hash", h), nil
		case id <= channelBase:
			cid := channelBase - id
			h, ok := c.channels[cid]
			if !ok {
				return nil, fmt.Errorf("gogram: no access hash for channel %d yet", cid)
			}
			return TL("inputPeerChannel", "channel_id", cid, "access_hash", h), nil
		default:
			return TL("inputPeerChat", "chat_id", -id), nil
		}
	}
	return nil, fmt.Errorf("gogram: unsupported peer type %T", peer)
}

// SendOption adjusts a sent message.
type SendOption func(*Object)

// ReplyTo makes the message a reply to message id.
func ReplyTo(id int) SendOption {
	return func(o *Object) { o.Fields["reply_to"] = TL("inputReplyToMessage", "reply_to_msg_id", id) }
}

// Silent sends without a notification sound.
func Silent() SendOption { return func(o *Object) { o.Fields["silent"] = true } }

// SendMessage sends text to a peer: a user/chat/channel id, "me", or "@username".
func (c *Client) SendMessage(ctx context.Context, peer any, text string, opts ...SendOption) (*Object, error) {
	ip, err := c.inputPeer(ctx, peer)
	if err != nil {
		return nil, err
	}
	rid := int64(binary.LittleEndian.Uint64(randBytes(8)))
	req := TL("messages.sendMessage", "peer", ip, "message", text, "random_id", rid)
	for _, o := range opts {
		o(req)
	}
	v, err := c.Invoke(ctx, req)
	if err != nil {
		return nil, err
	}
	o, _ := v.(*Object)
	return o, nil
}

// GetMe returns the logged-in account.
func (c *Client) GetMe(ctx context.Context) (*Object, error) {
	v, err := c.Invoke(ctx, TL("users.getUsers", "id", []*Object{TL("inputUserSelf")}))
	if err != nil {
		return nil, err
	}
	l, _ := v.([]any)
	if len(l) == 0 {
		return nil, errors.New("gogram: empty getUsers answer")
	}
	return l[0].(*Object), nil
}
