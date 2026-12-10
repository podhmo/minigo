package web

import "github.com/podhmo/minigo/examples/inertia-ziggylike/routes"

func Define(router *routes.Router, handlers routes.Handlers) {
	router.Get("home", "/", handlers.Home)
	router.Get("home", "/again", handlers.Home)
}
