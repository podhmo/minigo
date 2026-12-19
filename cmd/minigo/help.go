package main

// helps maps a help topic or command name to its text; "" is the overview.
var helps = map[string]string{
	"":          overviewHelp,
	"discovery": discoveryHelp,
	"run": `usage: minigo run <ref> [Func] [flags] [-- script args...]
       minigo run file.go... [Func] [flags] [-- script args...]
       minigo <ref> [Func] [-- script args...]

Run Func (default: main) in the package <ref> and print its result
unless it returns nothing. A list of .go files runs like
'go run a.go b.go': the named files form one package. Arguments after
-- become the script's os.Args[1:]; os.Args[0] is <ref>.

Exit status:
  0 success, including os.Exit(0)
  1 any other run failure
  2 script panic (usage errors also exit 2)
  3 runtime trap
  N os.Exit(N)

Executable-script prologue:
  ///usr/bin/env minigo "$0" -- "$@"; exit
The first line is a Go comment, but a shell fallback can execute it.
Keep -- in that line so shell arguments become script arguments.

flags (accepted before or after <ref>):
  --entry Func     function to run (same as the positional Func)
  --deny pkg,...   make importing these packages fail with a clear error
  --src pkg,...    interpret these packages from source even where a
                   host-bound version exists
  --tags tag,...   build tags for file selection, like go build -tags
  --full-trace     show interpreted stdlib frames the traceback folds
                   (same as MINIGO_TRACEBACK=all)
  --cpuprofile f   write a CPU profile of the interpreter to f
                   (default: $MINIGO_CPUPROFILE)
  --memprofile f   write an allocation profile of the interpreter to f
                   at exit (default: $MINIGO_MEMPROFILE)
  --scriptprofile f
                   write a profile of the script's own functions and
                   lines to f (default: $MINIGO_SCRIPTPROFILE)
  -h, --help       show this help

--cpuprofile and --memprofile profile minigo itself; --scriptprofile
samples the interpreted program's call stacks (wall time, excluding
time parked on channels and select). All three are pprof profiles: read
them with go tool pprof. The env defaults let a wrapper script that runs
minigo be profiled without editing its command line.
`,
	"repl": `usage: minigo repl

Start an interactive session over a scratch <repl> package. Its command
inventory is below; :help inside the session prints the same commands.

` + replHelp,
	"vet": `usage: minigo vet <ref> [--special import/path.Sym]...

List calls in <ref> to stub declarations (body: panic("minigo intrinsic"))
that are neither bound nor registered as special forms. Exits 1 if any
are found. This is a static registration check, not a general deep trap
enumerator.

flags:
  --special import/path.Sym   treat Sym as registered, as an embedding
                              app would via RegisterSpecial (repeatable)
  -h, --help                  show this help
`,
	"version": `usage: minigo version
       minigo --version

Print the minigo build version. Release binaries report their module
version (for example v0.1.0); local builds report a VCS pseudo-version
when available, or devel with the VCS revision. The output also includes
the Go toolchain version and platform that built the binary.

flags:
  -h, --help   show this help
`,
	"gen-intrinsics": `usage: minigo gen-intrinsics -output <dir> <ref>...

Emit a Go file per package under <dir> with a Bind(*minigo.Engine)
function that registers the package's exported members as host-bound
symbols. Use the generated files from embedding code; generation is
a host-binding convenience, not runtime reflection over arbitrary Go
members.

flags:
  -output <dir>   directory to write the generated files to (required)
  -h, --help      show this help
`,
	"examples": `examples:

Run one file as a script:
  minigo run script.go

Run a package entry function with script arguments:
  minigo run ./cmd/tool --entry Main -- -verbose input.txt

Force a package to interpret from source when its host binding is
incomplete or when editing a copy of that package:
  minigo run ./app --src encoding/json,text/template

Profile a run (see minigo help env for the environment-variable forms):
  minigo run ./app --cpuprofile cpu.pprof --scriptprofile script.pprof
  go tool pprof cpu.pprof
`,
	"env": `environment variables:

  MINIGO_CPUPROFILE     default for --cpuprofile: write a pprof CPU
                        profile of the minigo interpreter itself
  MINIGO_MEMPROFILE     default for --memprofile: write a pprof
                        allocation profile of the interpreter at exit
  MINIGO_SCRIPTPROFILE  default for --scriptprofile: write a pprof
                        profile of the script's own functions and lines
  MINIGO_TRACEBACK      set to all to show interpreted stdlib frames
                        that tracebacks fold by default

Command-line flags override these defaults. The environment variables
are useful when minigo is launched by a wrapper or executable script and
editing its command line is inconvenient.
`,
}
