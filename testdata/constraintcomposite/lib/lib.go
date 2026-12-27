package lib

type N int

type S []N

func TildeN[T ~[]N](x T) T { return x }

func ExactN[T []N](x T) T { return x }

func ExactFunc[T func(N)](x T) T { return x }

func TildeInt[T ~[]int](x T) T { return x }

func TildeChan[T ~chan N](x T) T { return x }

func TildeRecvChan[T ~<-chan N](x T) T { return x }

func First[S ~[]E, E any](s S) E { return s[0] }
