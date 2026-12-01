package app

type User struct{ Name string }

func LoadUser(id int) User { return User{Name: "real"} }

func LoadScore(id int) (int, error) { return 1, nil }

var initScore int

func init() { initScore, _ = LoadScore(3) }

func InitScore() int { return initScore }

func Render() string {
	u := LoadUser(1)
	return u.Name
}

func RenderValue() string {
	f := LoadUser
	u := f(2)
	return u.Name
}

func PassUser(u User) User { return u }

func PassUserPtr(u *User) *User { return u }

func RoundTrip() string {
	u := PassUser(User{Name: "roundtrip"})
	return u.Name
}

func RoundTripPtr() string {
	type box struct{ u User }
	b := box{u: User{Name: "ptr"}}
	p := PassUserPtr(&b.u)
	return p.Name
}

func Score() int {
	n, err := LoadScore(3)
	if err != nil {
		return -1
	}
	return n
}
