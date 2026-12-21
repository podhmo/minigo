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

func PassRecursive() string {
	return acceptRecursive(host.NewRecursive())
}

func PassRecursiveList() string {
	return acceptRecursiveList(host.NewRecursiveList())
}

func accept(n hf.Node) string {
	return "ok"
}

func acceptRecursive(n hf.RecursiveNode) string {
	return "ok"
}

func acceptRecursiveList(n hf.RecursiveListNode) string {
	return "ok"
}
