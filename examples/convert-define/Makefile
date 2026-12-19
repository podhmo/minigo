.PHONY: test clean e2e update-golden check-toolchain

test:
	go test -v ./...

# Verifies the define package's generic methods under the module floor
# toolchain. `go vet -tags codegen` additionally type-checks the DSL
# file's calls. The floor is read from go.mod so the check does not
# depend on the ambient `go version`; the toolchain is auto-downloaded
# on first run.
GO_FLOOR := $(shell sed -n 's/^go //p' go.mod)

check-toolchain:
	GOTOOLCHAIN=go$(GO_FLOOR) go build ./define
	GOTOOLCHAIN=go$(GO_FLOOR) go vet -tags codegen ./e2e_test

# The 'e2e' and 'test' targets are separate because in CI,
# the generation step (e2e) and the testing step (test) are run independently.
# The 'update-golden' target is for local development to update testdata.
update-golden:
	go test -v . -update

# e2e_test/ is tracked; `e2e` only rewrites generated.go, so restore it.
clean:
	git checkout -- e2e_test/generated.go

e2e:
	go run . -file ./e2e_test/mappings.go -output ./e2e_test/generated.go --tags e2e
	go test -v -tags=e2e ./e2e_test/...
