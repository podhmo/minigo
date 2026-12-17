package lib

// adAccountType is an enum written with conversions.
type adAccountType string

const (
	adAccountTypeGoogle   = adAccountType("google")
	adAccountTypeFacebook = adAccountType("facebook")
)

// weekday repeats a conversion initializer implicitly.
type weekday int

const (
	sunday = weekday(iota)
	monday
	tuesday = monday + 1
)

// unit derives members from members.
type unit int64

const nano unit = 1

const (
	micro = 1000 * nano
	milli = 1000 * micro
)

// plain is not an enum: nothing is declared with it.
type plain int

// notMember is untyped.
const notMember = 1 << 3

func useEnums() []any {
	return []any{adAccountTypeGoogle, adAccountTypeFacebook, sunday, tuesday, milli, plain(0), notMember}
}
