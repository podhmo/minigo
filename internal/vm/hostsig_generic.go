package vm

import "github.com/podhmo/minigo/internal/hostbridge"

type hostSigPair struct {
	source string
	host   hostbridge.Type
}

type hostSigSeen map[hostSigPair]bool
