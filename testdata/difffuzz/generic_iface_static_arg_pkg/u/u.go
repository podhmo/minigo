package u

type F interface{ X() int }
type f struct{}

func (*f) X() int { return 1 }
func NewF() F     { return &f{} }
