package framecells

func RefSeesLaterWrites() int {
	x := 1
	x = 2
	p := &x
	x = 3
	return *p
}

func RefsAlias() int {
	x := 1
	p := &x
	q := &x
	*p = 4
	return *q
}

func LoopRebindKeepsPublishedCell() int {
	var p *int
	for i := 0; i < 2; i++ {
		x := i
		if i == 0 {
			p = &x
		}
	}
	return *p
}

func LoopRebindKeepsCapturedCell() int {
	var fn func() int
	for i := 0; i < 2; i++ {
		x := i
		if i == 0 {
			fn = func() int { return x }
		}
	}
	return fn()
}
