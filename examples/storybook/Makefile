.PHONY: help render preview preview-watch preview-multi preview-multi-watch list export test

PREVIEW_ADDR ?= 127.0.0.1:6006
PKG ?= ./app
STORY ?= StoryUser
OUT ?= /tmp/minigo-storybook-out

help:
	@printf '%s\n' \
		'Direct minigo use (sufficient for inspecting one HTML page):' \
		'make render      Run one Story directly with minigo (STORY=StoryUser)' \
		'  Save HTML: make render STORY=StoryUser > /tmp/story-user.html' \
		'' \
		'Optional helper (discovery, snapshots, or repeated browser reloads):' \
		'make preview     Optional browser helper (PREVIEW_ADDR=127.0.0.1:6006)' \
		'make preview-watch  Same, reloading open pages on file changes (-watch)' \
		'make preview-multi  Serve classic + experimental books in one index (port 6008)' \
		'make preview-multi-watch  Same, with one live-reload loop' \
		'make list        List stories (PKG=./app)' \
		'make export      Export stories and a browser index (OUT=/tmp/minigo-storybook-out)' \
		'  export saves a snapshot; preview re-renders on each request.' \
		'' \
		'Verification (not required for previewing):' \
		'make test        Check HTTP behavior, direct CLI output, and helper output'

# Direct minigo use: save stdout as HTML and open it in a browser.
# Keep stdout suitable for redirection to an HTML file. Resolve PKG before -C.
render:
	@go -C ../../cmd/minigo run ./ run --tags story "$(abspath $(PKG))" "$(STORY)"

# Optional helper: discovery, saved snapshots, and a server for editing loops.
preview:
	go -C ./cmd/storybook run ./ -http "$(PREVIEW_ADDR)" "$(abspath $(PKG))"

# Same server with live reload: open pages refresh on every file change.
preview-watch:
	go -C ./cmd/storybook run ./ -watch -http "$(PREVIEW_ADDR)" "$(abspath $(PKG))"

# Two independent books in one index: classic source interpretation and
# the experimental compiled host boundary keep separate engine setups.
preview-multi:
	go -C ./cmd/multibook run ./ -http 127.0.0.1:6008 -classic "$(abspath ./app)" -experimental "$(abspath ./experimental)"

preview-multi-watch:
	go -C ./cmd/multibook run ./ -watch -http 127.0.0.1:6008 -classic "$(abspath ./app)" -experimental "$(abspath ./experimental)"

list:
	go -C ./cmd/storybook run ./ -list "$(abspath $(PKG))"

export:
	go -C ./cmd/storybook run ./ -o "$(abspath $(OUT))" "$(abspath $(PKG))"

test:
	go test ./...
	go test -tags story ./...
