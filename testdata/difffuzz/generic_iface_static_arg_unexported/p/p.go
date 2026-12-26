package p

type sealed interface{ M() int }
type s struct{}

func (s) M() int                { return 1 }
func (s) seal()                 {}
func New() sealed               { return s{} }
func Anon() interface{ seal() } { return s{} }
func Two() (sealed, error)      { return s{}, nil }

var V = New()
var W = Anon()
