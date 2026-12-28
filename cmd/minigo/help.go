package main

// overviewHelp is the top-level command router shown by minigo help.
const overviewHelp = `minigo runs Go source lazily, without a build step.

usage:
  minigo run <ref> [Func] [flags] [-- script args...]    run one function
  minigo run file.go... [Func] [flags] [-- script args...]
  minigo <ref> [Func] [-- script args...]                  shorthand for run
  minigo repl                                             interactive exploration
  minigo test [dir | dir/...] [flags]                     run *_test.go files
  minigo vet <ref> [--special import/path.Sym]...         find names that will not resolve
  minigo inspect outline|def|doc|symbols|refs|impl ...    look up declarations by name
  minigo gen-intrinsics -output <dir> <ref>...            generate host bindings
  minigo version                                          print build version
  minigo help [topic]                                     command details

<ref> is a package directory (., ./dir, /abs/dir) or an import path
resolved from the current directory's module. A directory ref that
crosses into a nested module is rejected; run inside the owning module
instead. Named .go files keep go run file.go semantics.

Run 'minigo help <command>' or 'minigo <command> -h' for details.
Use 'minigo help examples' for small end-to-end examples, 'minigo help env'
for environment variables, and 'minigo help discovery' for API discovery.
`

// discoveryHelp is the offline router for inventory and documentation lookup.
// Keep it a router: exact API shape belongs to go doc, not this text.
const discoveryHelp = `discovery:

Do not memorize minigo API inventories; query the current installation.

Go embedding API:
  go doc github.com/podhmo/minigo
  go doc -all github.com/podhmo/minigo
  go doc github.com/podhmo/minigo.Engine

script-facing inspect declarations (repository copy):
  go doc github.com/podhmo/minigo/inspect
  go doc -all github.com/podhmo/minigo/inspect

Declarations of your module and its dependencies, by name:
  minigo inspect symbols <text>
  minigo inspect def <symbol>
  minigo inspect refs <symbol>
  minigo inspect impl <interface>
  minigo help inspect

CLI and live session state:
  minigo help [topic]
  minigo repl, then :help / :ls / :doc / :comp
Operator guide (not embedded in this binary):
  https://github.com/podhmo/minigo/tree/main/skills/minigo-agent-guide
Examples:    https://github.com/podhmo/minigo/tree/main/examples
Design docs: https://github.com/podhmo/minigo/tree/main/docs/ja
In a checkout: skills/minigo-agent-guide/, examples/, docs/ja/.
Use go doc for exact signatures; use guide references for semantics and
pitfalls that signatures cannot express.
Failure workflow: classify a failure as script panic, runtime trap, host
error, or policy rejection before changing code. For a missing host symbol,
consider Bind/gen-intrinsics or --src. For syntax behind a bound package,
use inspect.SourceOf. For a nested-module directory ref, run minigo inside
the owning module.
`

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
	"test": `usage: minigo test [dir | dir/...] [flags]

Run the *_test.go files of the package directory dir (default: .),
the way 'go test -v' reports them: === RUN / --- PASS|FAIL|SKIP lines,
'ok  <pkg>' or 'FAIL <pkg>' trailers, exit 1 when a test fails,
panics, or hits an interpreter trap (SKIP alone does not fail the suite).

The directory builds as its test variant: the non-test files plus the
internal (same-package) *_test.go files form one package. External
'package foo_test' files form a second one that imports that variant;
its tests run after the internal ones. All of them run one after
another in one process, so package variables and goroutines carry over;
--isolate separates them. A bound host "testing" provides *testing.T,
testing.Short and testing.Verbose. flag.Parse sees no arguments.

dir/... runs every package below dir that belongs to the same module,
one after another, each with its own directory as the working directory.
Like the go tool it skips vendor, testdata and names starting with "."
or "_". -timeout applies to each package; -failfast also stops before
the next package.

A package that passed is not run again until something it read changes;
its output is printed again with "(cached)" in place of the time. What
counts are its sources and those of the packages it loads, the files and
environment variables its tests read, the flags, and minigo itself. A run
that starts a process, looks one up, connects to another machine, or
leaves an environment variable changed is never kept, nor is a failure.
The clock, modification times, and output to os.Stderr are not tracked.
-count 1 runs everything again. Tests read an empty standard input unless
-count is given. See 'minigo help env' for where passes are kept.

--changed-since rev runs only the packages that changes since the git
revision rev affect: commits after the merge base of rev and HEAD,
uncommitted edits, and untracked files that git does not ignore. That is
the package of each changed .go file and the packages that import it,
directly or not. A change of go.mod selects its whole module. Any other
file, such as one in testdata, selects the nearest package at or above it
and those that embed it; a test that reads files elsewhere is not selected
by them. Packages outside a module always run.
  minigo test ./... --changed-since origin/main   what a branch changed
  minigo test ./... --changed-since HEAD          what is not committed

flags (accepted before or after dir):
  -v                stream === RUN / --- lines and test output
  -run pat          run only tests whose name matches the unanchored
                    regexp; "/" separates levels (like go test -run)
  -count n          run the suite n times (default 1), ignoring earlier passes
  -timeout d        fail after a duration like 30s; t.Cleanup functions not yet run are skipped
  -short            bound to testing.Short()
  -failfast         stop scheduling tests after the first failure
  --isolate         run each test in a fresh interpreter session
  --goroot dir      resolve standard-library source under dir
  --changed-since rev
                    run only the packages affected by changes since rev
  --tagged tag      also select files needing this build tag, running only tests declared there
  --tags tag,...    build tags for file selection, like go build -tags
  --deny pkg,...    make importing these packages fail with a clear error
  --src pkg,...     interpret these packages from source even where a host-bound version exists
  --empty pkg,...   import these packages as if they had no code, e.g. a
                    database driver the tests never use
  --full-trace      show interpreted stdlib frames the traceback folds
  --cpuprofile f    write a CPU profile of the interpreter to f
                    (default: $MINIGO_CPUPROFILE)
  --memprofile f    write an allocation profile of the interpreter to f
                    at exit (default: $MINIGO_MEMPROFILE)
  --scriptprofile f write a profile of the script's own functions and
                    lines to f (default: $MINIGO_SCRIPTPROFILE)
  -h, --help        show this help

Profiling reruns tests instead of reusing a cached pass. See 'minigo help run'
for what the three profiles mean.

Not supported in this version (reported loudly): FuzzXxx, examples with an // Output: comment, testing/synctest, t.Parallel scheduling, t.Chdir.
`,
	"repl": `usage: minigo repl

Start an interactive session over a scratch <repl> package. Its command
inventory is below; :help inside the session prints the same commands.

` + replHelp,
	"vet": `usage: minigo vet <ref> [--special import/path.Sym]...

Report what would fail in <ref> once a run reaches it, without running it:
  - names that nothing declares
  - pkg.Name where the imported package has no such member, or where the
    host binding of the package lacks it
  - calls to stub declarations (body: panic("minigo intrinsic")) that are
    neither bound nor registered as special forms
Exits 1 if any are found. Fields, methods and types are not checked, nor
are *_test.go files. An import that cannot be located is not reported.

flags:
  --special import/path.Sym   treat Sym as registered, as an embedding
                              app would via RegisterSpecial (repeatable)
  -h, --help                  show this help
`,
	"inspect": `usage: minigo inspect outline <file.go | package>...    list declarations
       minigo inspect def <symbol>...                   print doc and source
       minigo inspect doc <symbol | package>...         print signature and doc
       minigo inspect symbols <text>                    search the module by name
       minigo inspect refs <symbol>...                  list the uses of a symbol
       minigo inspect impl <interface>...               list the types that implement it

Look up declarations by name instead of reading whole files. Only syntax
is read: nothing is run or type-checked, and code that does not build
still answers.

  minigo inspect symbols Resolver       where is it declared?
  minigo inspect outline ./resolve      what does this package declare?
  minigo inspect def Engine.Run         what does it do?
  minigo inspect refs Engine.Run        where is it used?
  minigo inspect impl io.Reader         which types here implement it?
  minigo inspect doc strings.Builder    what is it, and can a script use it?

Before changing a function, run def and refs on it. For a method, refs also
names the other methods with the same name and signature, such as those of a
wrapper or of an interface that asks for more: if your change affects them
too, run refs on each. The tests refs lists are those that name the
function; others may reach it through its callers. There is no rename: use
gopls.

A package is a directory (., ./dir) or an import path, as in minigo run.
A symbol is one of
  import/path.Name     import/path.Type.Member     ./dir.Type.Member
where Member is a method, a struct field or an interface method. Inside
the current module a shorter form works while it names one symbol: Name,
Type.Member, or either after a package name or the end of an import path.
Otherwise the candidates are listed. Promoted members are found under the
type that declares them. (*Type).Member is read as Type.Member.

doc also tells how minigo sees a top-level name: "bound" to the host,
interpreted from "source", or "missing" when Go has it but the host
binding does not (a script that uses it fails; see --src in help run).

outline lists a method under its type only when both are in one file. With
--json those are in the type's "members", and methods from other files are in
the "decls" of their own file: read both to get all methods of a type.

symbols matches Name and Type.Method, the methods of interfaces included,
ignoring case, in the module of the current directory. Test files are
included. Nested modules are not.

refs searches the module of the current directory, test files included, for
uses of a symbol of the module or of a dependency. Types are followed
without type-checking: a use is listed when its type leads to the symbol,
not because the name is the same. Places it cannot resolve are listed as
undecided instead of being dropped: those, and what the notes say was not
read, are all that needs a check by hand. For a method,
calls through an interface that its type implements are listed after the
direct ones: they may reach it.

impl searches the module for the types, interfaces included, that implement
an interface of the module or of a dependency; * marks those of which only
a pointer does. A generic type or interface counts when some type arguments
fit. Types declared inside a function are not searched. Several interfaces
can be asked about at once, those of the standard library too; one that no
type implements is answered with 0.

--in looks inside a dependency, or at one part of the module: symbols, refs
and impl then search that package and those below it, and the shorter form
of a symbol is looked up there. A dependency keeps the versions of the
current module, so there is no need to change to its directory.

  minigo inspect symbols --in modernc.org/sqlite Driver
  minigo inspect refs --in modernc.org/sqlite Driver.Open
  minigo inspect impl --in ./internal io.Reader
  minigo inspect impl --in modernc.org/sqlite \
      database/sql/driver.Pinger database/sql/driver.NamedValueChecker

What an answer leaves out (excluded or broken files, matches past --limit)
is reported on stderr, or under "notes" with --json: read it before you
conclude that something does not exist. For an excluded file it shows the
//go:build expression, whose tags --tags takes. Files for story and for
!story are never read together: --also-tags answers for both at once, with
each place listed once.

  minigo inspect refs --also-tags story --also-tags e2e Engine.Run

Exits 1 if an argument was not found.

A script asks what refs and impl answer with inspect.SearchIn(dir) and
gets values to filter: go doc github.com/podhmo/minigo/inspect.Search

flags:
  --json          print one JSON object: results, notes, errors, and for
                  symbols, refs and impl the total number of matches
  --in package    all but outline: search this package and those below it
                  instead of the current module
  --limit n       symbols, refs, impl: print at most n matches (default
                  50, 0 for all)
  --tags tag,...  build tags for file selection, like go build -tags
  --also-tags tag,...
                  def, symbols, refs, impl: answer again with these tags
                  added to those of --tags, and merge the answers; may be
                  repeated
  -h, --help      show this help
`,
	"version": `usage: minigo version
       minigo --version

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

Find a declaration, read it, and list its uses:
  minigo inspect symbols Resolver
  minigo inspect def Engine.Run
  minigo inspect refs Engine.Run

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
  MINIGO_CACHE          absolute directory for the passes minigo test
                        keeps, or off to keep and use none (default:
                        minigo in the user's cache directory). Deleting
                        it is safe; entries go after 5 days without use

Command-line flags override the first four. The environment variables
are useful when minigo is launched by a wrapper or executable script and
editing its command line is inconvenient.
`,
}
