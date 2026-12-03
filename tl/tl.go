package tl

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"reflect"
	"strconv"
	"strings"
)

// Schema layer shipped with this release (from Telegram's public TL schema).
const Layer = 225

type param struct {
	name  string
	typ   string // type without the flag prefix
	field string // flag field name ("flags", "flags2") or ""
	bit   uint
}

type ctor struct {
	id       uint32
	name     string
	params   []param
	typ      string
	isMethod bool
}

var (
	byID       = map[uint32]*ctor{}
	ctorByName = map[string]*ctor{}
	methByName = map[string]*ctor{}
)

const (
	idVector    = 0x1cb5c415
	idGzip      = 0x3072cfa1
	idBoolTrue  = 0x997275b5
	idBoolFalse = 0xbc799737
)

func init() {
	schemaGz, err := base64.StdEncoding.DecodeString(schemaB64)
	if err != nil {
		panic(err)
	}
	zr, err := gzip.NewReader(bytes.NewReader(schemaGz))
	if err != nil {
		panic(err)
	}
	raw, err := io.ReadAll(zr)
	if err != nil {
		panic(err)
	}
	var s struct {
		Constructors [][]json.RawMessage `json:"constructors"`
		Methods      [][]json.RawMessage `json:"methods"`
	}
	if err := json.Unmarshal(raw, &s); err != nil {
		panic(err)
	}
	load := func(rows [][]json.RawMessage, isMethod bool) {
		for _, r := range rows {
			c := &ctor{isMethod: isMethod}
			var id uint32
			var ps [][]string
			json.Unmarshal(r[0], &id)
			json.Unmarshal(r[1], &c.name)
			json.Unmarshal(r[2], &ps)
			json.Unmarshal(r[3], &c.typ)
			c.id = id
			for _, p := range ps {
				pp := param{name: p[0], typ: p[1]}
				if q, t, ok := strings.Cut(p[1], "?"); ok {
					f, b, _ := strings.Cut(q, ".")
					n, _ := strconv.Atoi(b)
					pp.field, pp.bit, pp.typ = f, uint(n), t
				}
				c.params = append(c.params, pp)
			}
			if isMethod {
				methByName[c.name] = c
			} else {
				byID[c.id] = c
				ctorByName[c.name] = c
			}
		}
	}
	load(s.Constructors, false)
	load(s.Methods, true)
}

// MethodType returns the TL result type of an API method.
func MethodType(name string) (string, bool) {
	m, ok := methByName[name]
	if !ok {
		return "", false
	}
	return m.typ, true
}

// Object is a TL constructor or method call with named fields.
type Object struct {
	Name   string
	Fields map[string]any
}

// TL builds an Object from alternating key, value pairs.
func TL(name string, kv ...any) *Object {
	o := &Object{Name: name, Fields: map[string]any{}}
	for i := 0; i+1 < len(kv); i += 2 {
		o.Fields[kv[i].(string)] = kv[i+1]
	}
	return o
}

func (o *Object) Get(k string) any {
	if o == nil {
		return nil
	}
	return o.Fields[k]
}

func (o *Object) Str(k string) string {
	switch v := o.Get(k).(type) {
	case string:
		return v
	case []byte:
		return string(v)
	}
	return ""
}

func (o *Object) Int(k string) int64 {
	switch v := o.Get(k).(type) {
	case int32:
		return int64(v)
	case int64:
		return v
	case int:
		return int64(v)
	}
	return 0
}

func (o *Object) Bool(k string) bool {
	b, _ := o.Get(k).(bool)
	return b
}

func (o *Object) Obj(k string) *Object {
	v, _ := o.Get(k).(*Object)
	return v
}

func (o *Object) List(k string) []any {
	v, _ := o.Get(k).([]any)
	return v
}

func (o *Object) String() string {
	if o == nil {
		return "<nil>"
	}
	return fmt.Sprintf("%s%v", o.Name, o.Fields)
}

func lookup(name string) (*ctor, error) {
	if c, ok := ctorByName[name]; ok {
		return c, nil
	}
	if c, ok := methByName[name]; ok {
		return c, nil
	}
	return nil, fmt.Errorf("gogram: unknown TL name %q", name)
}

// ---- encoding ----

func putBytes(b *bytes.Buffer, v []byte) {
	n := len(v)
	if n < 254 {
		b.WriteByte(byte(n))
		n++
	} else {
		b.Write([]byte{254, byte(len(v)), byte(len(v) >> 8), byte(len(v) >> 16)})
		n += 4
	}
	b.Write(v)
	for ; n%4 != 0; n++ {
		b.WriteByte(0)
	}
}

// ToInt64 converts an integer-ish value to int64.
func ToInt64(v any) (int64, bool) { return toInt64(v) }

func toInt64(v any) (int64, bool) {
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return rv.Int(), true
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return int64(rv.Uint()), true
	}
	return 0, false
}

// Marshal serializes an Object (boxed: constructor id first).
func Marshal(o *Object) ([]byte, error) {
	var b bytes.Buffer
	if err := writeObject(&b, o); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func writeObject(b *bytes.Buffer, o *Object) error {
	if o == nil {
		return errors.New("gogram: nil object")
	}
	c, err := lookup(o.Name)
	if err != nil {
		return err
	}
	binary.Write(b, binary.LittleEndian, c.id)
	return writeParams(b, c, o)
}

func present(v any, typ string) bool {
	if v == nil {
		return false
	}
	if typ == "true" {
		bv, _ := v.(bool)
		return bv
	}
	return true
}

func writeParams(b *bytes.Buffer, c *ctor, o *Object) error {
	for _, p := range c.params {
		if p.typ == "#" {
			var fl uint32
			for _, q := range c.params {
				if q.field == p.name && present(o.Fields[q.name], q.typ) {
					fl |= 1 << q.bit
				}
			}
			binary.Write(b, binary.LittleEndian, fl)
			continue
		}
		v := o.Fields[p.name]
		if p.field != "" {
			if !present(v, p.typ) {
				continue
			}
		} else if v == nil && p.typ != "true" {
			return fmt.Errorf("gogram: %s: missing field %q", c.name, p.name)
		}
		if err := writeValue(b, p.typ, v); err != nil {
			return fmt.Errorf("%s.%s: %w", c.name, p.name, err)
		}
	}
	return nil
}

func writeValue(b *bytes.Buffer, t string, v any) error {
	switch t {
	case "true":
		return nil
	case "int":
		n, ok := toInt64(v)
		if !ok {
			return fmt.Errorf("want int, got %T", v)
		}
		binary.Write(b, binary.LittleEndian, int32(n))
	case "long":
		n, ok := toInt64(v)
		if !ok {
			return fmt.Errorf("want long, got %T", v)
		}
		binary.Write(b, binary.LittleEndian, n)
	case "double":
		f, ok := v.(float64)
		if !ok {
			return fmt.Errorf("want double, got %T", v)
		}
		binary.Write(b, binary.LittleEndian, math.Float64bits(f))
	case "int128", "int256":
		bs, ok := v.([]byte)
		want := 16
		if t == "int256" {
			want = 32
		}
		if !ok || len(bs) != want {
			return fmt.Errorf("want %d bytes for %s", want, t)
		}
		b.Write(bs)
	case "string", "bytes":
		switch x := v.(type) {
		case string:
			putBytes(b, []byte(x))
		case []byte:
			putBytes(b, x)
		default:
			return fmt.Errorf("want string, got %T", v)
		}
	case "Bool":
		x, ok := v.(bool)
		if !ok {
			return fmt.Errorf("want bool, got %T", v)
		}
		if x {
			binary.Write(b, binary.LittleEndian, uint32(idBoolTrue))
		} else {
			binary.Write(b, binary.LittleEndian, uint32(idBoolFalse))
		}
	default:
		if strings.HasPrefix(t, "Vector<") || strings.HasPrefix(t, "vector<") {
			inner := t[7 : len(t)-1]
			rv := reflect.ValueOf(v)
			if rv.Kind() != reflect.Slice {
				return fmt.Errorf("want slice, got %T", v)
			}
			if t[0] == 'V' {
				binary.Write(b, binary.LittleEndian, uint32(idVector))
			}
			binary.Write(b, binary.LittleEndian, int32(rv.Len()))
			for i := 0; i < rv.Len(); i++ {
				if err := writeValue(b, inner, rv.Index(i).Interface()); err != nil {
					return err
				}
			}
			return nil
		}
		o, ok := v.(*Object)
		if !ok {
			return fmt.Errorf("want *Object for %s, got %T", t, v)
		}
		return writeObject(b, o)
	}
	return nil
}

// ---- decoding ----

// Decoder reads TL values off a byte buffer. It backs the MTProto transport;
// most users want Unmarshal instead.
type Decoder struct{ r reader }

// NewDecoder starts decoding b.
func NewDecoder(b []byte) *Decoder { return &Decoder{r: reader{b: b}} }

// Object reads one TL value (constructor, vector or primitive).
func (d *Decoder) Object() (any, error) { return d.r.object() }

// Uint32 reads a little-endian uint32.
func (d *Decoder) Uint32() (uint32, error) { return d.r.u32() }

// PutBytes writes v as a TL byte string into b.
func PutBytes(b *bytes.Buffer, v []byte) { putBytes(b, v) }

// Bytes reads a TL byte string.
func (d *Decoder) Bytes() ([]byte, error) { return d.r.bytes() }

// Take reads n raw bytes.
func (d *Decoder) Take(n int) ([]byte, error) { return d.r.take(n) }

// Offset is how many bytes have been consumed.
func (d *Decoder) Offset() int { return d.r.off }

// Gunzip unpacks gzip_packed content.
func Gunzip(z []byte) ([]byte, error) { return gunzip(z) }

// ErrShort marks truncated TL data.
var ErrShort = errShort

// IDGzip is the constructor id of gzip_packed.
const IDGzip = idGzip

type reader struct {
	b   []byte
	off int
}

var errShort = errors.New("gogram: unexpected end of TL data")

func (r *reader) take(n int) ([]byte, error) {
	if n < 0 || r.off+n > len(r.b) {
		return nil, errShort
	}
	s := r.b[r.off : r.off+n]
	r.off += n
	return s, nil
}

func (r *reader) u32() (uint32, error) {
	s, err := r.take(4)
	if err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint32(s), nil
}

func (r *reader) bytes() ([]byte, error) {
	s, err := r.take(1)
	if err != nil {
		return nil, err
	}
	n, hdr := int(s[0]), 1
	if n == 254 {
		h, err := r.take(3)
		if err != nil {
			return nil, err
		}
		n, hdr = int(h[0])|int(h[1])<<8|int(h[2])<<16, 4
	}
	d, err := r.take(n)
	if err != nil {
		return nil, err
	}
	pad := (4 - (hdr+n)%4) % 4
	if _, err := r.take(pad); err != nil {
		return nil, err
	}
	return append([]byte(nil), d...), nil
}

// Unmarshal parses one boxed object.
func Unmarshal(data []byte) (*Object, error) {
	r := &reader{b: data}
	v, err := r.value("Object")
	if err != nil {
		return nil, err
	}
	o, ok := v.(*Object)
	if !ok {
		return nil, fmt.Errorf("gogram: top-level value is %T, not an object", v)
	}
	return o, nil
}

// UnmarshalAs parses data whose static type is typ (for example "Vector<User>").
func UnmarshalAs(data []byte, typ string) (any, error) {
	r := &reader{b: data}
	return r.value(typ)
}

func (r *reader) object() (any, error) {
	id, err := r.u32()
	if err != nil {
		return nil, err
	}
	switch id {
	case idGzip:
		z, err := r.bytes()
		if err != nil {
			return nil, err
		}
		zr, err := gzip.NewReader(bytes.NewReader(z))
		if err != nil {
			return nil, err
		}
		raw, err := io.ReadAll(zr)
		if err != nil {
			return nil, err
		}
		return (&reader{b: raw}).object()
	case idBoolTrue:
		return true, nil
	case idBoolFalse:
		return false, nil
	}
	c, ok := byID[id]
	if !ok {
		return nil, fmt.Errorf("gogram: unknown constructor 0x%08x", id)
	}
	o := &Object{Name: c.name, Fields: map[string]any{}}
	flags := map[string]uint32{}
	for _, p := range c.params {
		if p.typ == "#" {
			f, err := r.u32()
			if err != nil {
				return nil, err
			}
			flags[p.name] = f
			o.Fields[p.name] = int32(f)
			continue
		}
		if p.field != "" && flags[p.field]&(1<<p.bit) == 0 {
			continue
		}
		v, err := r.value(p.typ)
		if err != nil {
			return nil, fmt.Errorf("%s.%s: %w", c.name, p.name, err)
		}
		o.Fields[p.name] = v
	}
	return o, nil
}

func (r *reader) value(t string) (any, error) {
	switch t {
	case "true":
		return true, nil
	case "int":
		u, err := r.u32()
		return int32(u), err
	case "long":
		s, err := r.take(8)
		if err != nil {
			return nil, err
		}
		return int64(binary.LittleEndian.Uint64(s)), nil
	case "double":
		s, err := r.take(8)
		if err != nil {
			return nil, err
		}
		return math.Float64frombits(binary.LittleEndian.Uint64(s)), nil
	case "int128":
		s, err := r.take(16)
		return append([]byte(nil), s...), err
	case "int256":
		s, err := r.take(32)
		return append([]byte(nil), s...), err
	case "string":
		s, err := r.bytes()
		return string(s), err
	case "bytes":
		return r.bytes()
	case "Bool":
		id, err := r.u32()
		if err != nil {
			return nil, err
		}
		switch id {
		case idBoolTrue:
			return true, nil
		case idBoolFalse:
			return false, nil
		}
		return nil, fmt.Errorf("bad Bool id 0x%08x", id)
	}
	if strings.HasPrefix(t, "Vector<") || strings.HasPrefix(t, "vector<") {
		if t[0] == 'V' {
			id, err := r.u32()
			if err != nil {
				return nil, err
			}
			if id != idVector {
				return nil, fmt.Errorf("expected vector id, got 0x%08x", id)
			}
		}
		n, err := r.u32()
		if err != nil {
			return nil, err
		}
		if int(n) > len(r.b) {
			return nil, errShort
		}
		inner := t[7 : len(t)-1]
		out := make([]any, 0, n)
		for i := uint32(0); i < n; i++ {
			v, err := r.value(inner)
			if err != nil {
				return nil, err
			}
			out = append(out, v)
		}
		return out, nil
	}
	return r.object()
}

func gunzip(z []byte) ([]byte, error) {
	zr, err := gzip.NewReader(bytes.NewReader(z))
	if err != nil {
		return nil, err
	}
	return io.ReadAll(zr)
}
