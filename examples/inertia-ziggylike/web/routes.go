// Package web is interpreted by minigo at server startup. It is also valid
// Go so editors and ordinary package tests can typecheck the route calls.
package web

import "github.com/podhmo/minigo/examples/inertia-ziggylike/routes"

func Define() {
	routes.Get("home", "/", "Home")
	defineUsers("/users")
}

func defineUsers(base string) {
	routes.Get("users.index", base, "Users/Index")
	routes.Get("users.create", base+"/create", "Users/Create")
	routes.Post("users.store", base, "")
	routes.Get("users.show", base+"/{id}", "Users/Show")
}
