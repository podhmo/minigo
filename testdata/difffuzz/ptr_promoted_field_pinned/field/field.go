package field

type Foreign struct{ n int }

func NewForeign(n int) Foreign { return Foreign{n} }
func Load(p *int) int          { return *p }
func Store(p *int, n int)      { *p = n }
