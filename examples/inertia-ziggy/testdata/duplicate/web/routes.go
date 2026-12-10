package web

import "github.com/podhmo/minigo/examples/inertia-ziggy/routes"

func Define() {
	routes.Get("home", "/", "Home")
	routes.Get("home", "/again", "Home")
}
