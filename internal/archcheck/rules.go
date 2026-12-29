package archcheck

// Rules is the allow list of module-internal import edges, keyed by the
// importing package's path relative to the module root ("." is the root
// package). It starts as a pin of the current graph; tightening it is
// an ownership design change, not mechanical cleanup. Every allowed edge must
// exist in the code and every existing edge must be allowed — the check
// fails on stale entries too, so the table always mirrors reality.
// Regenerate with `go run ./internal/cmd/archcheck -print`.
//
// A pkg_test file importing its own package does not count as an edge,
// so self-edges never appear.
var Rules = map[string][]string{
	".":                             {"internal/assetaudit", "internal/bind", "internal/builtin", "internal/bytecode", "internal/compile", "internal/execution", "internal/hostbridge", "internal/index", "internal/inputlog", "internal/minireflect", "internal/replhooks", "internal/runtime", "internal/source", "internal/spike", "internal/stdlib", "internal/stdlib/atomic", "internal/stdlib/base64", "internal/stdlib/bufio", "internal/stdlib/bytealg", "internal/stdlib/bytes", "internal/stdlib/color", "internal/stdlib/context", "internal/stdlib/crand", "internal/stdlib/crc32", "internal/stdlib/csv", "internal/stdlib/errors", "internal/stdlib/filepath", "internal/stdlib/flate", "internal/stdlib/fmt", "internal/stdlib/godebug", "internal/stdlib/goruntime", "internal/stdlib/hex", "internal/stdlib/host", "internal/stdlib/html", "internal/stdlib/htmltemplate", "internal/stdlib/importmanager", "internal/stdlib/inspect", "internal/stdlib/io", "internal/stdlib/json", "internal/stdlib/maps", "internal/stdlib/math", "internal/stdlib/md5", "internal/stdlib/mrand", "internal/stdlib/net", "internal/stdlib/netip", "internal/stdlib/os", "internal/stdlib/osexec", "internal/stdlib/path", "internal/stdlib/png", "internal/stdlib/race", "internal/stdlib/reflect", "internal/stdlib/reflectlite", "internal/stdlib/regexp", "internal/stdlib/sha1", "internal/stdlib/sha256", "internal/stdlib/sha512", "internal/stdlib/slices", "internal/stdlib/sort", "internal/stdlib/strconv", "internal/stdlib/strings", "internal/stdlib/stringslite", "internal/stdlib/sync", "internal/stdlib/syscall", "internal/stdlib/testenv", "internal/stdlib/texttemplate", "internal/stdlib/time", "internal/stdlib/unicode", "internal/stdlib/unsafe", "internal/stdlib/utf8", "internal/testutil", "internal/typedef", "internal/vet", "internal/vm", "resolve", "syntax"},
	"cmd/minigo":                    {".", "internal/index", "internal/navigate", "internal/runtime", "internal/testrun", "repl", "resolve"},
	"host":                          {},
	"inspect":                       {"internal/index", "internal/navigate", "internal/runtime", "pkg/astwalk", "resolve", "syntax"},
	"integrationtest":               {".", "inspect", "integrationtest/hostseqiface", "integrationtest/hostsliceview", "integrationtest/hosttaskelem", "internal/compile", "internal/index", "internal/runtime", "internal/spike", "internal/testutil", "repl", "resolve", "runtime", "special"},
	"integrationtest/hostseqiface":  {"integrationtest/hosttaskelem", "integrationtest/hostweird"},
	"integrationtest/hosttaskelem":  {},
	"integrationtest/hostweird":     {},
	"internal/affected":             {},
	"internal/archcheck":            {"pkg/gentest"},
	"internal/assetaudit":           {"internal/index", "syntax"},
	"internal/bind":                 {"internal/runtime"},
	"internal/builtin":              {"internal/compile", "internal/hostbridge", "internal/minireflect", "internal/runtime", "internal/source", "internal/vm"},
	"internal/bytecode":             {"syntax"},
	"internal/cmd/archcheck":        {"internal/archcheck"},
	"internal/cmd/genbind":          {".", "internal/index", "internal/runtime"},
	"internal/cmd/genifaces":        {},
	"internal/cmd/simcheck":         {},
	"internal/compile":              {"internal/bytecode", "internal/index", "internal/namesuggest", "internal/runtime", "internal/semantics", "internal/source", "internal/spike", "syntax"},
	"internal/execution":            {},
	"internal/hostbridge":           {"internal/inputlog", "internal/minireflect", "internal/process", "internal/runtime"},
	"internal/index":                {"pkg/astwalk", "syntax"},
	"internal/inputlog":             {},
	"internal/minireflect":          {"internal/runtime", "internal/templatefiles", "syntax"},
	"internal/namesuggest":          {},
	"internal/process":              {},
	"internal/pathspelling":         {},
	"internal/replhooks":            {"internal/bytecode", "internal/execution", "internal/index", "internal/runtime", "internal/vm", "resolve", "syntax"},
	"internal/runtime":              {"internal/bytecode", "internal/execution", "internal/index", "internal/namesuggest", "internal/spike", "special", "syntax"},
	"internal/semantics":            {"internal/index", "syntax"},
	"internal/skillsverify":         {},
	"internal/source":               {"internal/index", "internal/inputlog", "internal/runtime", "internal/semantics", "syntax"},
	"internal/spike":                {},
	"internal/stdlib":               {"internal/builtin", "internal/hostbridge", "internal/inputlog", "internal/pathspelling", "internal/runtime", "internal/vm"},
	"internal/stdlib/atomic":        {"internal/runtime", "internal/stdlib"},
	"internal/stdlib/base64":        {"internal/runtime", "internal/stdlib", "internal/stdlib/io"},
	"internal/stdlib/bufio":         {"internal/hostbridge", "internal/runtime", "internal/stdlib", "internal/stdlib/io"},
	"internal/stdlib/bytealg":       {"internal/runtime", "internal/stdlib"},
	"internal/stdlib/bytes":         {"internal/hostbridge", "internal/runtime", "internal/stdlib"},
	"internal/stdlib/color":         {"internal/runtime", "internal/stdlib"},
	"internal/stdlib/context":       {"internal/hostbridge", "internal/runtime", "internal/stdlib", "internal/vm"},
	"internal/stdlib/crand":         {"internal/hostbridge", "internal/runtime", "internal/stdlib", "internal/stdlib/io"},
	"internal/stdlib/crc32":         {"internal/runtime", "internal/stdlib"},
	"internal/stdlib/csv":           {"internal/runtime", "internal/stdlib", "internal/stdlib/io"},
	"internal/stdlib/errors":        {"internal/hostbridge", "internal/runtime", "internal/stdlib"},
	"internal/stdlib/filepath":      {"internal/bind", "internal/hostbridge", "internal/pathspelling", "internal/runtime", "internal/stdlib"},
	"internal/stdlib/fmt":           {"internal/hostbridge", "internal/minireflect", "internal/runtime", "internal/stdlib", "internal/stdlib/fmterr", "internal/stdlib/goruntime", "internal/stdlib/io", "internal/stdlib/json", "internal/stdlib/time"},
	"internal/stdlib/godebug":       {"internal/runtime", "internal/stdlib"},
	"internal/stdlib/goruntime":     {"internal/hostbridge", "internal/inputlog", "internal/runtime", "internal/stdlib", "internal/stdlib/context", "internal/vm"},
	"internal/stdlib/hex":           {"internal/runtime", "internal/stdlib", "internal/stdlib/io"},
	"internal/stdlib/host":          {"internal/bind", "internal/runtime", "internal/stdlib"},
	"internal/stdlib/html":          {"internal/runtime", "internal/stdlib"},
	"internal/stdlib/htmltemplate":  {"internal/runtime", "internal/stdlib", "internal/stdlib/texttemplate", "internal/templatefiles"},
	"internal/stdlib/importmanager": {"internal/runtime", "internal/stdlib", "pkg/importmanager"},
	"internal/stdlib/inspect":       {"inspect", "internal/hostbridge", "internal/index", "internal/inputlog", "internal/runtime", "internal/stdlib", "resolve"},
	"internal/stdlib/io":            {"internal/hostbridge", "internal/runtime", "internal/stdlib"},
	"internal/stdlib/json":          {"internal/hostbridge", "internal/minireflect", "internal/runtime", "internal/stdlib", "internal/stdlib/io"},
	"internal/stdlib/maps":          {"internal/runtime", "internal/stdlib"},
	"internal/stdlib/math":          {"internal/runtime", "internal/stdlib"},
	"internal/stdlib/md5":           {"internal/runtime", "internal/stdlib"},
	"internal/stdlib/mrand":         {"internal/runtime", "internal/stdlib"},
	"internal/stdlib/net":           {"internal/hostbridge", "internal/inputlog", "internal/runtime", "internal/stdlib"},
	"internal/stdlib/netip":         {"internal/runtime", "internal/stdlib"},
	"internal/stdlib/os":            {"internal/bind", "internal/hostbridge", "internal/inputlog", "internal/pathspelling", "internal/runtime", "internal/stdlib"},
	"internal/stdlib/osexec":        {"internal/bind", "internal/inputlog", "internal/runtime", "internal/stdlib", "internal/stdlib/context"},
	"internal/stdlib/path":          {"internal/runtime", "internal/stdlib"},
	"internal/stdlib/flate":         {"internal/runtime", "internal/stdlib", "internal/stdlib/io"},
	"internal/stdlib/png":           {"internal/runtime", "internal/stdlib"},
	"internal/stdlib/race":          {"internal/runtime", "internal/stdlib"},
	"internal/stdlib/reflect":       {"internal/hostbridge", "internal/runtime", "internal/stdlib"},
	"internal/stdlib/reflectlite":   {"internal/minireflect", "internal/runtime"},
	"internal/stdlib/regexp":        {"internal/runtime", "internal/stdlib"},
	"internal/stdlib/sha1":          {"internal/runtime", "internal/stdlib"},
	"internal/stdlib/sha256":        {"internal/runtime", "internal/stdlib"},
	"internal/stdlib/sha512":        {"internal/runtime", "internal/stdlib"},
	"internal/stdlib/slices":        {"internal/hostbridge", "internal/minireflect", "internal/runtime", "internal/stdlib"},
	"internal/stdlib/sort":          {"internal/hostbridge", "internal/runtime", "internal/stdlib", "internal/stdlib/fmt", "internal/vm"},
	"internal/stdlib/strconv":       {"internal/runtime", "internal/stdlib"},
	"internal/stdlib/strings":       {"internal/hostbridge", "internal/runtime", "internal/stdlib"},
	"internal/stdlib/stringslite":   {"internal/runtime", "internal/stdlib"},
	"internal/stdlib/sync":          {"internal/runtime", "internal/stdlib", "internal/stdlib/context"},
	"internal/stdlib/syscall":       {"internal/runtime", "internal/stdlib"},
	"internal/stdlib/testenv":       {"internal/runtime", "internal/stdlib"},
	"internal/stdlib/texttemplate":  {"internal/runtime", "internal/stdlib", "internal/stdlib/fmt", "internal/stdlib/json", "internal/templatefiles", "internal/vm"},
	"internal/stdlib/time":          {"internal/hostbridge", "internal/runtime", "internal/stdlib", "internal/vm"},
	"internal/stdlib/unicode":       {"internal/runtime", "internal/stdlib"},
	"internal/stdlib/unsafe":        {"internal/hostbridge", "internal/minireflect", "internal/runtime", "internal/stdlib"},
	"internal/stdlib/utf8":          {"internal/hostbridge", "internal/runtime", "internal/stdlib"},
	"internal/navigate":             {"internal/inputlog", "internal/namesuggest", "pkg/locator", "resolve", "syntax"},
	"internal/templatefiles":        {"internal/inputlog"},
	"internal/testrun":              {".", "internal/affected", "internal/index", "internal/inputlog", "internal/runtime", "internal/source", "internal/testrun/mtesting", "resolve", "syntax"},
	"internal/testrun/mtesting":     {"internal/hostbridge", "internal/runtime", "internal/stdlib"},
	"internal/testutil":             {},
	"internal/typedef":              {"internal/bytecode", "internal/hostbridge", "internal/index", "internal/runtime", "syntax"},
	"internal/vet":                  {"internal/index", "internal/runtime", "pkg/astwalk", "syntax"},
	"internal/vm":                   {"internal/bytecode", "internal/hostbridge", "internal/index", "internal/inputlog", "internal/namesuggest", "internal/process", "internal/runtime", "internal/spike", "internal/templatefiles", "syntax"},
	"pkg/astwalk":                   {},
	"pkg/gentest":                   {},
	"pkg/importmanager":             {},
	"pkg/locator":                   {},
	"pkg/modulewalk":                {"pkg/locator", "resolve", "syntax"},
	"repl":                          {".", "internal/compile", "internal/index", "internal/replhooks", "internal/runtime", "pkg/locator", "pkg/modulewalk", "resolve", "syntax"},
	"resolve":                       {"internal/pathspelling", "pkg/locator"},
	"runtime":                       {"internal/runtime"},
	"special":                       {"syntax"},
	"syntax":                        {},
	"tools/difffuzz":                {},
	"tools/gomsandbox":              {},
	"tools/methodwalkprobe":         {"."},
	"tools/oapibench":               {},
	"tools/tmpltests":               {".", "internal/testrun"},
	"x/storybook":                   {".", "resolve", "x/storybook/fixture"},
	"x/storybook/fixture":           {"internal/runtime"},
	"x/testkit":                     {".", "internal/testrun"},
}

// BannedCalls lists selector calls a package directory must never
// make — the ratchet for "queries go through the adapter" rules like
// M2-4's "compile never materializes an import itself". Keyed by
// package dir under the module root.
var BannedCalls = map[string][]string{
	"internal/compile": {"Materialize", "EnsureReady", "EnsureReadyRun"},
	// the source adapter loads to Indexed only — a call that runs
	// package initialization would make a type query start user code
	"internal/source": {"EnsureReady", "EnsureReadyRun", "EnsureConstsRun", "EnsureCompiled"},
}

// BannedImports lists import paths a package directory must never
// import — the P2-7 ratchet that all reflect-driven host-value work
// lives behind internal/hostbridge so vm/ stays reflect-free. Keyed by
// package dir under the module root.
var BannedImports = map[string][]string{
	"internal/vm": {"reflect"},
}

// SharedStateTypes are the execution-state types that must never appear
// in shared assets or their cache entries (M1-3): script cells,
// functions, type definitions and import refs are per-session runtime
// state. Keyed by fully qualified "pkg/path.Type".
var SharedStateTypes = map[string]bool{
	"github.com/podhmo/minigo/internal/runtime.Cell":      true,
	"github.com/podhmo/minigo/internal/runtime.Function":  true,
	"github.com/podhmo/minigo/internal/runtime.TypeDef":   true,
	"github.com/podhmo/minigo/internal/runtime.ImportRef": true,
}

// SharedFuncExempt lists fields allowed to hold forbidden or
// function-typed data inside shared assets: "StructName.FieldName" for
// struct fields, or the bare type name for a named func type. These are
// host-provided callbacks wired at engine construction, or known debt
// documented here until it is redesigned away.
var SharedFuncExempt = map[string]bool{
	"Function.Compile":               true, // engine-owned lazy compiler hook wired into each script function
	"PackageInstance.Bootstrap":      true, // engine-owned package initializer hook
	"PackageInstance.ConstBootstrap": true, // engine-owned const initializer hook
	"PackageInstance.RunInit":        true, // engine-owned init runner hook
	"ImportRef.Load":                 true, // engine-owned lazy package loader hook
	"ImportRef.LocateName":           true, // engine-owned package-name probe hook
	"TypeDef.HostNew":                true, // host bridge constructor for host-backed types
	"sharedAssets.hostPolicy":        true, // host config: decides which bound symbols are visible
	"SpecialFunc":                    true, // host-registered special forms (engine.Bind specials table)
	// Known debt: the script profiler keeps *runtime.Function only as
	// map keys for naming sampled frames (vm/profile.go). It is off by
	// default; revisit when the profiler moves out of shared assets.
	"profFrame.fn":   true,
	"Profiler.fnIDs": true,
}
