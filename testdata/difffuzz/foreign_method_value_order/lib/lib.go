package lib

type Counter int

func (c *Counter) Increment() int { *c++; return int(*c) }
