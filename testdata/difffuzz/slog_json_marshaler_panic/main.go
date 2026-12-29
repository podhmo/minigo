package main

import (
	"log/slog"
	"os"
)

type P struct{ msg any }

func (p P) MarshalJSON() ([]byte, error) { panic(p.msg) }
func (p P) MarshalText() ([]byte, error) { panic(p.msg) }
func main() {
	o := &slog.HandlerOptions{ReplaceAttr: func(g []string, a slog.Attr) slog.Attr {
		if a.Key == "time" {
			return slog.Attr{}
		}
		return a
	}}
	slog.New(slog.NewJSONHandler(os.Stdout, o)).Info("msg", "p", P{"boom"})
	slog.New(slog.NewTextHandler(os.Stdout, o)).Info("msg", "p", P{"boom"})
}
