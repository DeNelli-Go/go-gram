package gogram

import (
	"github.com/shamilhabeebnelli/go-gram/internal/mtproto"
	"github.com/shamilhabeebnelli/go-gram/tl"

	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// dcAuth is a saved authorization for one extra (media) data center.
type dcAuth struct {
	Key  string `json:"key"`
	Salt int64  `json:"salt"`
}

// pooledDC is one extra connection: its own session, message ids and
// initConnection state.
type pooledDC struct {
	sess   *Session
	ids    *mtproto.MsgIDs
	inited bool
}

// fileMigrateDC extracts the data center from a FILE_MIGRATE_n error.
func fileMigrateDC(e *RPCError) int {
	if strings.HasPrefix(e.Message, "FILE_MIGRATE_") {
		n, _ := strconv.Atoi(strings.TrimPrefix(e.Message, "FILE_MIGRATE_"))
		return n
	}
	return 0
}

// dcSession returns an authorized session to data center dc, dialing and
// authorizing it on first use. The authorization is imported from the main
// connection with auth.exportAuthorization and persisted in the session file.
func (c *Client) dcSession(ctx context.Context, dc int) (*pooledDC, error) {
	c.pmu.Lock()
	defer c.pmu.Unlock()
	if c.pool == nil {
		c.pool = map[int]*pooledDC{}
	}
	if p := c.pool[dc]; p != nil && p.sess.Err() == nil {
		return p, nil
	}
	addr, wireDC, err := c.dcAddr(dc)
	if err != nil {
		return nil, err
	}
	tr, err := mtproto.DialTransport(ctx, addr, c.cfg.Proxy)
	if err != nil {
		return nil, err
	}
	ids := mtproto.NewMsgIDs()
	var key [256]byte
	var salt int64
	saved := c.data.Media[dc]
	if raw, err := base64.StdEncoding.DecodeString(saved.Key); err == nil && len(raw) == 256 {
		copy(key[:], raw)
		salt = saved.Salt
	} else {
		res, err := mtproto.GenerateAuthKey(ctx, tr, ids, wireDC)
		if err != nil {
			tr.Close()
			return nil, err
		}
		key, salt = res.Key, res.Salt
	}
	p := &pooledDC{sess: mtproto.NewSession(tr, ids, key, salt), ids: ids}
	if saved.Key == "" {
		if err := c.authorizeDC(ctx, p, dc); err != nil {
			p.sess.Close()
			return nil, err
		}
		if c.data.Media == nil {
			c.data.Media = map[int]dcAuth{}
		}
		c.data.Media[dc] = dcAuth{Key: base64.StdEncoding.EncodeToString(key[:]), Salt: salt}
		c.saveSession()
	}
	c.pool[dc] = p
	return p, nil
}

// authorizeDC copies the logged-in authorization onto a fresh connection to dc.
func (c *Client) authorizeDC(ctx context.Context, p *pooledDC, dc int) error {
	if !c.Authorized() {
		return errors.New("gogram: log in before using other data centers")
	}
	v, err := c.Invoke(ctx, TL("auth.exportAuthorization", "dc_id", dc))
	if err != nil {
		return err
	}
	o, ok := v.(*Object)
	if !ok || o.Name != "auth.exportedAuthorization" {
		return fmt.Errorf("gogram: unexpected exportAuthorization answer %v", v)
	}
	_, err = c.invokePooled(ctx, p, TL("auth.importAuthorization",
		"id", o.Int("id"), "bytes", bytesOf(o.Get("bytes"))))
	return err
}

// invokePooled runs one request on a pooled session, wrapping the first call
// in initConnection.
func (c *Client) invokePooled(ctx context.Context, p *pooledDC, req *Object) (any, error) {
	typ, ok := tl.MethodType(req.Name)
	if !ok {
		return nil, fmt.Errorf("gogram: %q is not an API method", req.Name)
	}
	wire := req
	if !p.inited {
		wire = TL("invokeWithLayer", "layer", Layer, "query", TL("initConnection",
			"api_id", c.cfg.APIID, "device_model", c.cfg.DeviceModel, "system_version", "Go",
			"app_version", c.cfg.AppVersion, "system_lang_code", c.cfg.LangCode, "lang_pack", "",
			"lang_code", c.cfg.LangCode, "query", req))
	}
	body, err := tl.Marshal(wire)
	if err != nil {
		return nil, err
	}
	v, err := p.sess.Call(ctx, body, typ)
	if err == nil {
		p.inited = true
	}
	return v, err
}

// InvokeDC runs a request on data center dc, following further FILE_MIGRATE
// moves between centers. Media downloads land here after the main connection
// answers FILE_MIGRATE.
func (c *Client) InvokeDC(ctx context.Context, dc int, req *Object) (any, error) {
	for attempt := 0; attempt < 4; attempt++ {
		p, err := c.dcSession(ctx, dc)
		if err != nil {
			return nil, err
		}
		v, err := c.invokePooled(ctx, p, req)
		var re *RPCError
		if errors.As(err, &re) {
			if nd := fileMigrateDC(re); nd != 0 && nd != dc {
				dc = nd
				continue
			}
			if d := re.FloodWait(); d > 0 && d <= 10*time.Second {
				select {
				case <-time.After(d + 200*time.Millisecond):
					continue
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			}
		}
		return v, err
	}
	return nil, errors.New("gogram: too many data center moves")
}

// dropPool closes every pooled connection. Saved authorizations are kept.
func (c *Client) dropPool() {
	c.pmu.Lock()
	defer c.pmu.Unlock()
	for dc, p := range c.pool {
		p.sess.Close()
		delete(c.pool, dc)
	}
}
