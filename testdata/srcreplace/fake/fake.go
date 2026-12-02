package fake

import "github.com/podhmo/minigo/testdata/srcreplace/app"

var (
	calls int
	label = "fake"
)

func LoadUser(id int) app.User {
	calls++
	return app.User{Name: label}
}

func Calls() int { return calls }
