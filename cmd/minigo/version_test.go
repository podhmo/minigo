package main

import (
	"bytes"
	goruntime "runtime"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestFormatCLIVersion(t *testing.T) {
	suffix := " (" + goruntime.Version() + " " + goruntime.GOOS + "/" + goruntime.GOARCH + ")\n"
	for _, tc := range []struct {
		name string
		in   cliVersion
		want string
	}{
		{"release", cliVersion{version: "v0.1.0"}, "minigo version v0.1.0" + suffix},
		{"local pseudo-version", cliVersion{version: "v0.0.0-20261219000000-0123456789ab"}, "minigo version v0.0.0-20261219000000-0123456789ab" + suffix},
		{"devel", cliVersion{version: "(devel)"}, "minigo version devel" + suffix},
		{"revision", cliVersion{version: "(devel)", revision: "0123456789abcdef"}, "minigo version devel+0123456789ab" + suffix},
		{"dirty", cliVersion{version: "(devel)", revision: "0123456789abcdef", modified: true}, "minigo version devel+0123456789ab-dirty" + suffix},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if diff := cmp.Diff(tc.want, formatCLIVersion(tc.in)); diff != "" {
				t.Errorf("formatCLIVersion mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestWriteVersion(t *testing.T) {
	var out bytes.Buffer
	if err := writeVersion(&out, nil); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	for _, want := range []string{"minigo version ", goruntime.Version(), goruntime.GOOS + "/" + goruntime.GOARCH} {
		if !strings.Contains(got, want) {
			t.Errorf("version output missing %q: %q", want, got)
		}
	}
}
