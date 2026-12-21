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

func PassEmbedded() string {
	return acceptEmbedded(host.NewEmbeddedImpl())
}

func PassRecursive() string {
	return acceptRecursive(host.NewRecursive())
}

func PassRecursiveList() string {
	return acceptRecursiveList(host.NewRecursiveList())
}

func PassTask() string {
	return acceptTask(host.NewCorrectTask())
}

func PassWrongTask() string {
	return acceptTask(host.NewWrongTask())
}

func PassAliasTask() string {
	return acceptAliasTask(host.NewCorrectTask())
}

func PassNestedTask() string {
	return acceptNestedTask(host.NewCorrectNestedTask())
}

func PassWrongNestedTask() string {
	return acceptNestedTask(host.NewWrongNestedTask())
}

func accept(n hf.Node) string {
	return "ok"
}

func acceptEmbedded(n hf.EmbeddedNode) string {
	return "ok"
}

func acceptRecursive(n hf.RecursiveNode) string {
	return "ok"
}

func acceptRecursiveList(n hf.RecursiveListNode) string {
	return "ok"
}

func acceptTask(n hf.TaskNode) string {
	return "ok"
}

func acceptAliasTask(n hf.AliasTaskNode) string {
	return "ok"
}

func acceptNestedTask(n hf.NestedTaskNode) string {
	return "ok"
}
