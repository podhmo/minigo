package crc32

import (
	"hash/crc32"

	"github.com/podhmo/minigo/internal/stdlib"
)

// Install binds hash/crc32 so interpreted callers never reach the
// architecture-specific assembly shims and internal/cpu feature probes.
func Install(bind stdlib.Bind) {
	tbl := hashCrc32GenEntries()
	tbl["Table"] = stdlib.HostType("hash/crc32.Table", func() any { return crc32.Table{} })
	bind("hash/crc32", tbl)
}
