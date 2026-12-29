package main

import (
	"encoding/xml"
	"fmt"
	"log/slog"
	"os"
)

type S struct{ A int }

var n int

func (s *S) String() string {
	n++
	if n > 5 {
		return "LOOP"
	}
	type plain S
	return fmt.Sprintf("<%v %+v>", (*plain)(s), plain(*s))
}

func (s S) Error() string {
	n++
	if n > 5 {
		return "LOOP"
	}
	type plain S
	return fmt.Sprintf("<%v %v>", (*plain)(&s), []plain{plain(s)})
}

type X struct {
	A int `xml:"a"`
}

func (x *X) MarshalXML(e *xml.Encoder, st xml.StartElement) error {
	n++
	if n > 5 {
		return fmt.Errorf("LOOP")
	}
	type plain X
	return e.EncodeElement((*plain)(x), st)
}

func (x X) LogValue() slog.Value {
	n++
	if n > 5 {
		return slog.StringValue("LOOP")
	}
	type plain X
	return slog.AnyValue((*plain)(&x))
}

func main() {
	fmt.Println(&S{1})
	n = 0
	fmt.Println(S{2})
	n = 0
	b, err := xml.Marshal(&X{3})
	fmt.Println(string(b), err)
	n = 0
	slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{ReplaceAttr: func(g []string, a slog.Attr) slog.Attr {
		if a.Key == "time" {
			return slog.Attr{}
		}
		return a
	}})).Info("m", "x", X{4})
}
