package stdlib

import (
	"os"

	"github.com/podhmo/minigo/internal/inputlog"
)

// Getenv, LookupEnv and Environ are those of package os, logged as inputs of
// the script. Bindings also use them as the Target a host call receives.

func Getenv(key string) string {
	inputlog.Env(key)
	return os.Getenv(key)
}

func LookupEnv(key string) (string, bool) {
	inputlog.Env(key)
	return os.LookupEnv(key)
}

func Environ() []string {
	inputlog.Environ()
	return os.Environ()
}
