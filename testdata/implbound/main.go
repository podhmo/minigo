// Package implbound embeds host-bound interfaces in local ones so
// inspect.Implementers can be checked against them: the bindings of
// fmt.Stringer and io.Reader carry their method specs, reflect.Type's
// only the method names, and strings.Builder is no interface at all.
package implbound

import (
	"context"
	"fmt"
	"image/color"
	"io"
	"reflect"
	"strings"
	"time"
)

// S requires exactly what fmt.Stringer requires.
type S interface{ fmt.Stringer }

// Mixed requires String() string and Name() string.
type Mixed interface {
	fmt.Stringer
	Name() string
}

// StrAlias is fmt.Stringer under a local name.
type StrAlias = fmt.Stringer

// ViaAlias reaches fmt.Stringer through the alias.
type ViaAlias interface{ StrAlias }

// R requires Read([]byte) (int, error).
type R interface{ io.Reader }

// Model's method names a type of its own package.
type Model interface{ color.Model }

// Ctx's methods name a type of another package.
type Ctx interface{ context.Context }

// T embeds a bound interface whose method set minigo cannot read.
type T interface{ reflect.Type }

// MixedT has a readable local method next to the unreadable embed.
type MixedT interface {
	Name() string
	reflect.Type
}

// B embeds a bound non-interface type: a constraint term.
type B interface{ strings.Builder }

// Str implements fmt.Stringer.
type Str struct{}

func (Str) String() string { return "" }

// PStr implements it through a pointer receiver.
type PStr struct{}

func (*PStr) String() string { return "" }

// Both implements Mixed.
type Both struct{}

func (Both) String() string { return "" }
func (Both) Name() string   { return "" }

// NameOnly lacks String.
type NameOnly struct{}

func (NameOnly) Name() string { return "" }

// BadStr has String with the wrong result.
type BadStr struct{}

func (BadStr) String() int { return 0 }

// None has no methods.
type None struct{}

// Wrap gets String promoted from Str.
type Wrap struct{ Str }

// EmbStringer gets String promoted from an embedded fmt.Stringer field.
type EmbStringer struct{ fmt.Stringer }

// Own spells the requirement locally.
type Own interface{ String() string }

// Rd implements R.
type Rd struct{}

func (Rd) Read(p []byte) (int, error) { return 0, nil }

// BadRd has Read with the wrong signature.
type BadRd struct{}

func (BadRd) Read() string { return "" }

// Conv implements Model.
type Conv struct{}

func (Conv) Convert(c color.Color) color.Color { return c }

// BadConv converts to another type.
type BadConv struct{}

func (BadConv) Convert(c color.Color) string { return "" }

// Background implements Ctx.
type Background struct{}

func (Background) Deadline() (deadline time.Time, ok bool) { return }
func (Background) Done() <-chan struct{}                   { return nil }
func (Background) Err() error                              { return nil }
func (Background) Value(key any) any                       { return nil }

// BadCtx has Deadline with the wrong signature.
type BadCtx struct{ Background }

func (BadCtx) Deadline() (int, bool) { return 0, false }
