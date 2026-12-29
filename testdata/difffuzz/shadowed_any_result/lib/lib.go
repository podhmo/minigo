package lib

func F(i int) (key any, err error) { return i, nil }
func G(i int) any                  { return i }

type S struct{ X any }

var V any = 1
