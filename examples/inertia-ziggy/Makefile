.PHONY: test build run dev

test:
	go test ./...

build:
	npm --prefix frontend run build

run: build
	go run .

dev:
	npm --prefix frontend run dev
