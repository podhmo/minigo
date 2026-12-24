package main

import (
	at "example.com/aliastype"
	"example.com/host"
	hs "hosttaskelem"
	"io"
	"sync/atomic"

	hf "github.com/podhmo/minigo/integrationtest/hostseqiface"
	"github.com/podhmo/minigo/integrationtest/hostweird"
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

func PassWrongEmbedded() string {
	return acceptEmbedded(host.NewOtherEmbeddedImpl())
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

func PassParagraphTask() string {
	return acceptParagraphTask(host.NewCorrectParagraphTask())
}

func PassAtomicTask() string {
	return acceptAtomicTask(host.NewCorrectAtomicTask())
}

func PassPtrTask() string {
	return acceptPtrTask(host.NewCorrectPtrTask())
}

func PassShortPathTask() string {
	return acceptShortPathTask(host.NewCorrectElemTask())
}

func PassTimePtrTask() string {
	return acceptTimePtrTask(host.NewCorrectTimePtrTask())
}

func PassSliceTask() string {
	return acceptSliceTask(host.NewCorrectSliceTask())
}

func PassAnonCb() string {
	return acceptAnonCb(host.NewCorrectAnonCb())
}

func PassWrongAnonCb() string {
	return acceptAnonCb(host.NewWrongAnonCb())
}

func PassWrongConcreteCb() string {
	return acceptEmbeddedCb(host.NewWrongConcreteCb())
}

func PassNestedSliceTask() string {
	return acceptNestedSliceTask(host.NewCorrectNestedSliceTask())
}

func PassGenTask() string {
	return acceptGenTask[int](host.NewCorrectSliceTask())
}

func PassPrivCb() string {
	return acceptPrivCb(host.NewCorrectPrivCb())
}

func PassPrivNext() string {
	return acceptPrivNext(host.NewCorrectPrivNext())
}

func PassSelfCb() string {
	return acceptSelfCb(host.NewCorrectSelfCb())
}

func PassAliasSliceNodeTask() string {
	return acceptAliasSliceNodeTask(host.NewCorrectSliceNodeTask())
}

func PassGStr() string {
	return acceptGStr(host.NewCorrectGStr())
}

func PassWrongGInt() string {
	return acceptGInt(host.NewCorrectGStr())
}

func PassGSliceIface() string {
	return acceptGSliceIface(host.NewCorrectGSliceIface())
}

func PassWrongEmbeddedAnon() string {
	return acceptEmbeddedCb(host.NewCorrectAnonCb())
}

func PassEmbIfaceNext() string {
	return acceptEmbIfaceNext(host.NewCorrectEmbIfaceNext())
}

func PassWeirdAliasTask() string {
	return acceptWeirdAliasTask(host.NewCorrectWeirdTask())
}

func PassWrongEmbIfaceNext() string {
	return acceptEmbIfaceNext(host.NewWrongEmbIfaceNext())
}

func PassNestedOrderNext() string {
	return acceptNestedOrderNext(host.NewCorrectNestedOrderNext())
}

func PassWrongRecursiveListInt() string {
	return acceptRecursiveList(host.NewWrongRecursiveListInt())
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

type paragraphTaskNode interface {
	Run() hf.Task[at.Paragraph]
}

func acceptParagraphTask(n paragraphTaskNode) string {
	return "ok"
}

type atomicTaskNode interface {
	Run() hf.Task[atomic.Value]
}

func acceptAtomicTask(n atomicTaskNode) string {
	return "ok"
}

type ptrTaskNode interface {
	Run() hf.Task[at.IntPtr]
}

func acceptPtrTask(n ptrTaskNode) string {
	return "ok"
}

type shortPathTaskNode interface {
	Run() hf.Task[hs.Elem]
}

func acceptShortPathTask(n shortPathTaskNode) string {
	return "ok"
}

type timePtrTaskNode interface {
	Run() hf.Task[at.TimePtr]
}

func acceptTimePtrTask(n timePtrTaskNode) string {
	return "ok"
}

type sliceTaskNode interface {
	Run() hf.Task[[]int]
}

func acceptSliceTask(n sliceTaskNode) string {
	return "ok"
}

type anonCbNode interface {
	Run() func(interface{ Kind() int })
}

func acceptAnonCb(n anonCbNode) string {
	return "ok"
}

type embeddedCbNode interface {
	Run() func(hf.Embedded)
}

func acceptEmbeddedCb(n embeddedCbNode) string {
	return "ok"
}

type nestedSliceTaskNode interface {
	Run() hf.Task[[]hf.Box[int]]
}

func acceptNestedSliceTask(n nestedSliceTaskNode) string {
	return "ok"
}

type genTaskNode[T any] interface {
	Run() hf.Task[[]T]
}

func acceptGenTask[T any](n genTaskNode[T]) string {
	return "ok"
}

type privCbNode interface {
	Run() func(interface {
		hf.PrivIface
		Extra() int
	})
}

func acceptPrivCb(n privCbNode) string {
	return "ok"
}

type selfIface interface {
	M() selfIface
}

type selfCbNode interface {
	Run() func(selfIface)
}

func acceptSelfCb(n selfCbNode) string {
	return "ok"
}

type myPrivIface interface {
	kind() int
}

type wrongPrivCbNode interface {
	Run() func(interface {
		myPrivIface
		Extra() int
	})
}

func acceptWrongPrivCb(n wrongPrivCbNode) string {
	return "ok"
}

func PassWrongPrivCb() string {
	return acceptWrongPrivCb(host.NewCorrectPrivCb())
}

func PassWrongPrivNext() string {
	return acceptWrongPrivNext(host.NewCorrectPrivNext())
}

type privNextNode interface {
	Run() hf.Next[interface {
		hf.PrivIface
		Extra() int
	}]
}

func acceptPrivNext(n privNextNode) string {
	return "ok"
}

type wrongPrivNextNode interface {
	Run() hf.Next[interface {
		myPrivIface
		Extra() int
	}]
}

func acceptWrongPrivNext(n wrongPrivNextNode) string {
	return "ok"
}

func PassWrongHostBoundNext() string {
	return acceptHostBoundNext(host.NewCorrectPrivNext())
}

type hostBoundNextNode interface {
	Run() hf.Next[interface{ io.Reader }]
}

func acceptHostBoundNext(n hostBoundNextNode) string {
	return "ok"
}

type aliasSliceNodeTaskNode interface {
	Run() hf.Task[[]hf.AliasNode]
}

func acceptAliasSliceNodeTask(n aliasSliceNodeTaskNode) string {
	return "ok"
}

type gStrNode interface {
	Run() hf.G[string]
}

func acceptGStr(n gStrNode) string {
	return "ok"
}

type gIntNode interface {
	Run() hf.G[int]
}

func acceptGInt(n gIntNode) string {
	return "ok"
}

type embIfaceNextNode interface {
	Run() hf.Next[interface {
		hf.Base
		Extra() int
	}]
}

func acceptEmbIfaceNext(n embIfaceNextNode) string {
	return "ok"
}

type weirdAliasTaskNode interface {
	Run() hf.Task[[]strange.AliasElem]
}

func acceptWeirdAliasTask(n weirdAliasTaskNode) string {
	return "ok"
}

type nestedOrderNextNode interface {
	Run() hf.Next[interface {
		M() interface {
			Zed()
			Alpha()
		}
	}]
}

func acceptNestedOrderNext(n nestedOrderNextNode) string {
	return "ok"
}

type gSliceIfaceNode interface {
	Run() hf.G[[]interface{ hf.Base }]
}

func acceptGSliceIface(n gSliceIfaceNode) string {
	return "ok"
}

func PassWrongGSliceIface() string {
	return acceptGSliceIface(host.NewCorrectGStr())
}
