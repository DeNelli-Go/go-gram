// Package gogram is a Telegram MTProto client library for users and bots.
//
// The high-level API lives here. The TL codec is in the tl package, the
// generated API surface in raw, and the MTProto wire protocol is internal.
package gogram

import (
	"math/big"

	"github.com/shamilhabeebnelli/go-gram/internal/mtproto"
	"github.com/shamilhabeebnelli/go-gram/tl"
)

// Object is a TL constructor or method call with named fields. It is an
// alias so the high-level API, the raw package and the tl codec share one type.
type Object = tl.Object

// Session is one encrypted MTProto connection to a data center.
type Session = mtproto.Session

// RPCError is an error answer from Telegram, such as FLOOD_WAIT_5.
type RPCError = mtproto.RPCError

// TL builds an Object from alternating key, value pairs.
func TL(name string, kv ...any) *Object { return tl.TL(name, kv...) }

// Marshal serializes an Object to its TL wire form.
func Marshal(o *Object) ([]byte, error) { return tl.Marshal(o) }

// Unmarshal decodes one TL object from data.
func Unmarshal(data []byte) (*Object, error) { return tl.Unmarshal(data) }

// UnmarshalAs decodes data as the TL type typ.
func UnmarshalAs(data []byte, typ string) (any, error) { return tl.UnmarshalAs(data, typ) }

// Layer is the Telegram API layer this build speaks.
const Layer = tl.Layer

func sha256sum(parts ...[]byte) []byte { return mtproto.Sha256Sum(parts...) }

func randBytes(n int) []byte { return mtproto.RandBytes(n) }

func isSafePrimeOK(p *big.Int, g int64) bool { return mtproto.IsSafePrimeOK(p, g) }

func toInt64(v any) (int64, bool) { return tl.ToInt64(v) }
