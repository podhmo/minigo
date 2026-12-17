package lib

// AdAccountType is an enum written with conversions.
type AdAccountType string

const (
	AdAccountTypeGoogle   = AdAccountType("google")
	AdAccountTypeFacebook = AdAccountType("facebook")
)

// Weekday repeats a conversion initializer implicitly.
type Weekday int

const (
	Sunday = Weekday(iota)
	Monday
	Tuesday = Monday + 1
)

// Unit derives members from members.
type Unit int64

const Nano Unit = 1

const (
	Micro = 1000 * Nano
	Milli = 1000 * Micro
)

// Plain is not an enum: nothing is declared with it.
type Plain int

// NotMember is untyped.
const NotMember = 1 << 3

func useEnums() []any {
	return []any{AdAccountTypeGoogle, AdAccountTypeFacebook, Sunday, Tuesday, Milli, Plain(0), NotMember}
}
