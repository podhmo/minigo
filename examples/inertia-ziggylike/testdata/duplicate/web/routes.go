package web

import "github.com/podhmo/minigo/examples/inertia-ziggylike/routes"

func Define() {
	routes.Get("home", "/", "Home")
	routes.Get("home", "/again", "Home")
}
