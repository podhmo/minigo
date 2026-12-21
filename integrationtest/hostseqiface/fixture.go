package hostseqiface

import (
	"iter"
	"sync/atomic"
	"time"

	"github.com/podhmo/minigo/integrationtest/hosttaskelem"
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

type Task[T any] func()

type TaskNode interface {
	Run() Task[int]
}

type CorrectTask struct{}

func (*CorrectTask) Run() Task[int] { return nil }

type WrongTask struct{}

func (*WrongTask) Run() Task[string] { return nil }

type Int = int

type AliasTaskNode interface {
	Run() Task[Int]
}

type Box[T any] func()

type NestedTaskNode interface {
	Run() Task[Box[int]]
}

type CorrectNestedTask struct{}

func (*CorrectNestedTask) Run() Task[Box[int]] { return nil }

type WrongNestedTask struct{}

func (*WrongNestedTask) Run() Task[Box[string]] { return nil }

type CorrectParagraphTask struct{}

func (*CorrectParagraphTask) Run() Task[Paragraph] { return nil }

type CorrectAtomicTask struct{}

func (*CorrectAtomicTask) Run() Task[atomic.Value] { return nil }

type CorrectPtrTask struct{}

func (*CorrectPtrTask) Run() Task[atomic.Pointer[int]] { return nil }

type CorrectElemTask struct{}

func (*CorrectElemTask) Run() Task[hosttaskelem.Elem] { return nil }

type CorrectTimePtrTask struct{}

func (*CorrectTimePtrTask) Run() Task[atomic.Pointer[time.Time]] { return nil }
