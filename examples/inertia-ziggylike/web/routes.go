// Package web contains the interpreted route definitions. It is valid Go so
// editors and ordinary package tests can typecheck the route calls.
package web

import "github.com/podhmo/minigo/examples/inertia-ziggylike/routes"

func Define(router *routes.Router, handlers routes.Handlers) {
	router.Get("home", "/", handlers.Home)
	defineUsers(router, "/users", handlers)
}

func defineUsers(router *routes.Router, base string, handlers routes.Handlers) {
	router.Get("users.index", base, handlers.UsersIndex)
	router.Get("users.create", base+"/create", handlers.UsersCreate)
	router.Post("users.store", base, handlers.UsersStore)
	router.Get("users.show", base+"/{id}", handlers.UsersShow)
}
