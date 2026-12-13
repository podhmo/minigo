package crc32

import (
	"github.com/podhmo/minigo/internal/stdlib"
)

// Install binds hash/crc32 so interpreted callers never reach the
// architecture-specific assembly shims and internal/cpu feature probes.
func Install(bind stdlib.Bind) {
	bind("hash/crc32", hashCrc32GenEntries())
}
