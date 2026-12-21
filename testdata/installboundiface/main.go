package main

import "example.com/host"

type Local interface {
	Other()
}

type Want interface {
	Get() Local
}

func Pass() string {
	return accept(host.NewHasReader())
}

func accept(w Want) string {
	return "ok"
}

type WantAnon interface {
	Get() interface{ Other() }
}

func PassAnon() string {
	return acceptAnon(host.NewHasReader())
}

func acceptAnon(w WantAnon) string {
	return "ok"
}
