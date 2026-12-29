package paramcopy

type pair struct {
	A [2]int
}

func mutateParam(p pair) {
	p.A[0] = 9
}

func ParamArrayDoesNotAlias() int {
	p := pair{A: [2]int{1, 2}}
	mutateParam(p)
	return p.A[0]
}

func (p pair) Mutate() {
	p.A[0] = 9
}

func DirectReceiverDoesNotAlias() int {
	p := pair{A: [2]int{1, 2}}
	p.Mutate()
	return p.A[0]
}

func MethodValueReceiverDoesNotAlias() int {
	p := pair{A: [2]int{1, 2}}
	m := p.Mutate
	m()
	return p.A[0]
}
