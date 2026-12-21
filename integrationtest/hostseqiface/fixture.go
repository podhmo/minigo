package hostseqiface

import "iter"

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
