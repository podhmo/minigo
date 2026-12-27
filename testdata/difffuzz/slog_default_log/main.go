package main

import (
	"fmt"
	"log"
	"log/slog"
	"os"
)

func main() {
	log.SetOutput(os.Stdout)
	log.SetFlags(0)
	l := slog.Default()
	fmt.Println(l != nil)
	l.Info("x", "path", "p")
	slog.Info("y", "k", 1)
	slog.Warn("z")
	slog.Debug("no")
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{ReplaceAttr: func(g []string, a slog.Attr) slog.Attr {
		if a.Key == "time" {
			return slog.Attr{}
		}
		return a
	}})))
	slog.Info("t")
	log.Print("via log")
}
