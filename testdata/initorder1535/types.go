package main

type box3[T any] struct{ inner T }
type box4[T any] struct{ inner T }
type outer4 struct{ box4[inner4] }
type box5[T any] struct{ inner T }
type outer5 struct{ box5[inner5] }

type item11 struct{}

func (item11) read() int { return later11 }

type box11[T any] struct{ value T }
type outer11[T any] struct{ box11[T] }
