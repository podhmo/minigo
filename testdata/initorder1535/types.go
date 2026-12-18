package main

type box3[T any] struct{ inner T }
type box4[T any] struct{ inner T }
type outer4 struct{ box4[inner4] }
type box5[T any] struct{ inner T }
type outer5 struct{ box5[inner5] }
