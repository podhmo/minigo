.PHONY: all test test-workspace test-root test-storybook-tag test-race-corpus test-race-rest test-spike test-race concurrency-stress todo-gc format clean lint go-mod-tidy-all difffuzz difffuzz-corpus tmpltests tmpltests-parse tmpltests-html tmpltests-examples tmpltests-html-examples tmpltests-all simcheck

all:
	go build ./...

format:
	# tracked .go files only: testdata holds intentionally-invalid Go (e.g.
	# generic methods) and *_go1NN.go sources are gated behind a newer go
	# release, so `goimports -w .` exits non-zero on them. `find` is not
	# portable (Windows System32\find.exe shadows GNU find); untracked new
	# files are still formatted by the next run once tracked.
	git ls-files '*.go' ':(exclude)testdata' ':(exclude)**/testdata' ':(exclude)*_go1[0-9][0-9].go' | xargs go tool goimports -w

lint:
	go vet ./...
	go tool staticcheck ./...

go-mod-tidy-all:
	for i in `git ls-files | grep 'go\.mod$$' | grep -v testdata | xargs dirname`; do pushd $$i; go mod tidy; popd; done

# `make test` runs every module's suite in ONE `go test` through
# test.work, a workspace file only this target activates (GOWORK): one
# build graph and one scheduler for all modules instead of a go command
# per module. TEST_MODULES must match test.work's `use` list; a module
# missing there fails loudly ("not one of the workspace modules").
# test-root / test-module/<dir> still run one module on its own.
TEST_MODULES := examples/task-run examples/convert-define examples/gen-sync examples/test-detect examples/minigo-generate examples/extract-schema examples/storybook examples/unexport .claude/skills/todo-md/todo-gc
test: test-workspace test-storybook-tag

test-workspace:
	GOWORK="$(CURDIR)/test.work" go test ./... $(addprefix ./,$(addsuffix /...,$(TEST_MODULES)))

test-root:
	go test ./...

test-module/%:
	go -C ./$* test ./...

test-storybook-tag:
	go -C ./examples/storybook test -tags story ./...

# test-race runs the root module's tests under the race detector; script
# goroutines share compiled code and typedefs, so CI runs it too.
test-race:
	go test -race ./...

# CI splits test-race over two runners: the difffuzz corpus (run twice,
# normal + strict lazy, ~60% of the race CPU) and everything else.
RACE_CORPUS_TESTS := ^(TestDiffRegressions|TestStrictLazyConformance)$$
test-race-corpus:
	go test -race -run '$(RACE_CORPUS_TESTS)' ./integrationtest

test-race-rest:
	go test -race -skip '$(RACE_CORPUS_TESTS)' ./...

# test-spike runs the C1-invariant test with the minigo_spike counters
# compiled in (internal/spike).
test-spike:
	go test -tags minigo_spike -run '^TestSpike' ./integrationtest

# Internal import-graph ratchet.
archcheck:
	go run ./internal/cmd/archcheck

# Similarity ratchet (TODO #238): gosimilarity pairs + in-process
# 8-line fragment windows vs internal/archcheck/similarity-baseline.json.
# Refresh the baseline with
#   make simcheck ARGS=-write-baseline
simcheck:
	@tmp=$$(mktemp); trap 'rm -f "$$tmp"' EXIT; 	gosimilarity --exclude 'testdata/**' --exclude 'examples/**' --exclude 'tools/**' --exclude '.claude/**' --min-tokens 30 --threshold 0.95 --format json . > "$$tmp" 	&& go run ./internal/cmd/simcheck -pairs "$$tmp" $(ARGS)

# Classified shared-engine stress; see docs/concurrency-stress.md. Reuses
# the callback/release fixture introduced with the fix in #1061.
CONCURRENCY_STRESS_CPU ?= 1,2,4
CONCURRENCY_STRESS_TIMEOUT ?= 2m
CONCURRENCY_STRESS_ARGS ?=
concurrency-stress:
	go test -race ./integrationtest -run '^TestConcurrencyStress$$' -count=1 -v -cpu=$(CONCURRENCY_STRESS_CPU) -timeout=$(CONCURRENCY_STRESS_TIMEOUT) -args -concurrency-stress $(CONCURRENCY_STRESS_ARGS)

# move [x] entries from TODO.md to TODO-archive.md, one greppable line per
# item (see .claude/skills/todo-md/gc.md)
todo-gc:
	go -C ./.claude/skills/todo-md/todo-gc run ./ -w ../../../..

# differential harness vs the go toolchain (see tools/difffuzz/README.md).
# override e.g. `make difffuzz DIFFFUZZ_ARGS="-domain num -seed 1"`
DIFFFUZZ_ARGS ?= -domain text -batches 16
difffuzz:
	go -C ./tools/difffuzz run ./ gen $(DIFFFUZZ_ARGS)

difffuzz-corpus:
	go -C ./tools/difffuzz run ./ corpus -goroot-tests $(DIFFFUZZ_CORPUS_ARGS)

# verbatim upstream tests under --src (see tools/tmpltests/README.md).
# override e.g. `make tmpltests TMPLTESTS_ARGS="-only TestExec"`
TMPLTESTS_ARGS ?=
TMPLTESTS_PARSE_TESTS ?= parse_test.go,lex_test.go
TMPLTESTS_HTML_TESTS ?= clone_test.go,content_test.go,css_test.go,escape_test.go,exec_test.go,html_test.go,js_test.go,multi_test.go,template_test.go,transition_test.go,url_test.go
# html/template runs source-interpreted: its dependencies need src mode
# too — text/template(+parse) for template.FuncMap, encoding/json(+hex,slices)
# for json.Marshaler.
TMPLTESTS_HTML_SRC ?= html/template,text/template,text/template/parse,encoding/json,encoding/hex,slices
tmpltests:
	go -C ./tools/tmpltests run ./ $(TMPLTESTS_ARGS)

tmpltests-parse:
	go -C ./tools/tmpltests run ./ -pkg text/template/parse -tests $(TMPLTESTS_PARSE_TESTS) $(TMPLTESTS_ARGS)

tmpltests-html:
	go -C ./tools/tmpltests run ./ -pkg html/template -tests $(TMPLTESTS_HTML_TESTS) -src $(TMPLTESTS_HTML_SRC) $(TMPLTESTS_ARGS)

# external example suites (package <base>_test) run under -examples:
# their Example funcs execute and stdout is checked against // Output:.
TMPLTESTS_TEXT_EXAMPLES ?= example_test.go,examplefiles_test.go,examplefunc_test.go
TMPLTESTS_HTML_EXAMPLES ?= example_test.go,examplefiles_test.go
tmpltests-examples:
	go -C ./tools/tmpltests run ./ -pkg text/template -tests $(TMPLTESTS_TEXT_EXAMPLES) -examples $(TMPLTESTS_ARGS)

tmpltests-html-examples:
	go -C ./tools/tmpltests run ./ -pkg html/template -tests $(TMPLTESTS_HTML_EXAMPLES) -src $(TMPLTESTS_HTML_SRC) -examples $(TMPLTESTS_ARGS)

tmpltests-all: tmpltests tmpltests-parse tmpltests-html tmpltests-examples tmpltests-html-examples

clean:
	go clean -cache -testcache # General Go clean
	# Example-specific cleaning should be done within their respective Makefiles
	# or by explicitly calling make -C examples/<example_dir> clean
	@echo "Root clean done. For example-specific cleaning, cd into example dir and run make clean."
