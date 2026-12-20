package resolve

import "os"

// PinAllowedRoots returns a configuration whose trusted paths are fixed
// now. A later rename or symlink replacement must not grant access to a
// new destination. Unresolvable roots grant nothing, even if all fail.
func (cfg BuildConfig) PinAllowedRoots() BuildConfig {
	if len(cfg.AllowedRoots) == 0 {
		cfg.pinnedRoots = nil
		return cfg
	}
	cfg.AllowedRoots = append([]string(nil), cfg.AllowedRoots...)
	cfg.pinnedRoots = make([]string, 0, len(cfg.AllowedRoots))
	for _, root := range cfg.AllowedRoots {
		if r, err := resolveSymlinkNearest(root); err == nil {
			info, statErr := os.Stat(root)
			if statErr == nil && !info.IsDir() {
				continue
			}
			if statErr != nil && !os.IsNotExist(statErr) {
				continue
			}
			cfg.pinnedRoots = append(cfg.pinnedRoots, r)
		}
	}
	return cfg
}

func (cfg BuildConfig) pinned() BuildConfig {
	if cfg.pinnedRoots == nil {
		return cfg.PinAllowedRoots()
	}
	return cfg
}
