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

type mixed struct {
	A [1]int
	S []int
}

func mutateMixed(m mixed) {
	m.A[0] = 9
	m.S[0] = 9
}

func ParamArraySliceCopyDepth() int {
	m := mixed{A: [1]int{1}, S: []int{1}}
	mutateMixed(m)
	if m.A[0] != 1 {
		return -1
	}
	if m.S[0] != 9 {
		return -2
	}
	return 1
}
