package hostseqiface

import (
	"iter"
)

type Node interface {
	Children() iter.Seq[Node]
}

type Paragraph struct{}

func (*Paragraph) Children() iter.Seq[Node] {
	return func(yield func(Node) bool) {}
}

type Wrong struct{}

func (*Wrong) Children() iter.Seq[int] {
	return func(yield func(int) bool) {}
}

type Base interface {
	Kind() int
}

type Embedded interface {
	Base
}

type EmbeddedNode interface {
	Callback() func(Embedded)
}

type EmbeddedImpl struct{}

func (*EmbeddedImpl) Callback() func(Embedded) { return nil }

type OtherBase interface {
	Kind() int
}

type OtherEmbedded interface {
	OtherBase
}

type OtherEmbeddedImpl struct{}

func (*OtherEmbeddedImpl) Callback() func(OtherEmbedded) { return nil }

type Next[T any] func() Next[T]

type RecursiveNode interface {
	Next() Next[Node]
}

type Recursive struct{}

func (*Recursive) Next() Next[Node] { return nil }

type RecursiveListNode interface {
	Next() Next[[]Node]
}

type RecursiveList struct{}

func (*RecursiveList) Next() Next[[]Node] { return nil }
