package main

import (
	"example.com/host"

	hf "github.com/podhmo/minigo/integrationtest/hostseqiface"
)

func Pass() string {
	return accept(host.NewParagraph())
}

func PassWrong() string {
	return accept(host.NewWrong())
}

func accept(n hf.Node) string {
	return "ok"
}
