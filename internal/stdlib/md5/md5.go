package md5

import (
	"github.com/podhmo/minigo/internal/stdlib"
)

func Install(bind stdlib.Bind) {
	bind("crypto/md5", cryptoMd5GenEntries())
}
