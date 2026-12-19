package main

import (
	"fmt"
	"io"
	"os"
	goruntime "runtime"
	"runtime/debug"
)

type cliVersion struct {
	version  string
	revision string
	modified bool
}

func readCLIVersion() cliVersion {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return cliVersion{}
	}
	v := cliVersion{version: info.Main.Version}
	for _, setting := range info.Settings {
		switch setting.Key {
		case "vcs.revision":
			v.revision = setting.Value
		case "vcs.modified":
			v.modified = setting.Value == "true"
		}
	}
	return v
}

func formatCLIVersion(v cliVersion) string {
	version := v.version
	if version == "" || version == "(devel)" {
		version = "devel"
		if v.revision != "" {
			revision := v.revision
			if len(revision) > 12 {
				revision = revision[:12]
			}
			version += "+" + revision
			if v.modified {
				version += "-dirty"
			}
		}
	}
	return fmt.Sprintf("minigo version %s (%s %s/%s)\n", version, goruntime.Version(), goruntime.GOOS, goruntime.GOARCH)
}

func version(args []string) error {
	return writeVersion(os.Stdout, args)
}

func writeVersion(w io.Writer, args []string) error {
	if len(args) == 1 && isHelpFlag(args[0]) {
		return errHelp
	}
	if len(args) != 0 {
		return usageErrorf("version takes no arguments")
	}
	fmt.Fprint(w, formatCLIVersion(readCLIVersion()))
	return nil
}
