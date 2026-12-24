package hostseqiface

import (
	"sync/atomic"
	"time"

	"github.com/podhmo/minigo/integrationtest/hosttaskelem"
	strange "github.com/podhmo/minigo/integrationtest/hostweird"
)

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

type WrongRecursiveListInt struct{}

func (*WrongRecursiveListInt) Next() Next[[]int] { return nil }

type CorrectSliceTask struct{}

func (*CorrectSliceTask) Run() Task[[]int] { return nil }

type CorrectAnonCb struct{}

func (*CorrectAnonCb) Run() func(interface{ Kind() int }) { return nil }

type WrongAnonCb struct{}

func (*WrongAnonCb) Run() func(interface{ Kind() string }) { return nil }

type Concrete struct{}

func (Concrete) Kind() int { return 0 }

type WrongConcreteCb struct{}

func (*WrongConcreteCb) Run() func(Concrete) { return nil }

type CorrectNestedSliceTask struct{}

func (*CorrectNestedSliceTask) Run() Task[[]Box[int]] { return nil }

type PrivIface interface {
	kind() int
}

type CorrectPrivCb struct{}

func (*CorrectPrivCb) Run() func(interface {
	PrivIface
	Extra() int
}) {
	return nil
}

type SelfIface interface {
	M() SelfIface
}

type CorrectSelfCb struct{}

func (*CorrectSelfCb) Run() func(SelfIface) { return nil }

type CorrectPrivNext struct{}

func (*CorrectPrivNext) Run() Next[interface {
	PrivIface
	Extra() int
}] {
	return nil
}

type AliasNode = Node

type CorrectSliceNodeTask struct{}

func (*CorrectSliceNodeTask) Run() Task[[]Node] { return nil }

type G[T any] interface {
	Ping()
}

type pingImpl struct{}

func (pingImpl) Ping() {}

type CorrectGStr struct{}

func (*CorrectGStr) Run() G[string] { return pingImpl{} }

type CorrectGSliceIface struct{}

func (*CorrectGSliceIface) Run() G[[]interface{ Base }] { return pingImpl{} }

type CorrectEmbIfaceNext struct{}

func (*CorrectEmbIfaceNext) Run() Next[interface {
	Base
	Extra() int
}] {
	return nil
}

type CorrectWeirdTask struct{}

func (*CorrectWeirdTask) Run() Task[[]strange.Elem] { return nil }

type WrongEmbIfaceNext struct{}

func (*WrongEmbIfaceNext) Run() Next[interface {
	Base
	Extra() string
}] {
	return nil
}

type CorrectNestedOrderNext struct{}

func (*CorrectNestedOrderNext) Run() Next[interface {
	M() interface {
		Zed()
		Alpha()
	}
}] {
	return nil
}
