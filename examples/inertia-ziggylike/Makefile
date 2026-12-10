.PHONY: test generate build run dev

test:
	go test ./...

generate:
	go generate ./...

build: generate
	npm --prefix frontend run build

run: build
	go run .

dev:
	npm --prefix frontend run dev
