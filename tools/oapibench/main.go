// Command oapibench tracks how long oapi-codegen takes under minigo.
//
//	go run ./tools/oapibench measure -harness ../minigo-usecasefuzz/realworld \
//	    -src-dir /tmp/targets -baseline /tmp/baseline-minigo > row.json
//	go run ./tools/oapibench html -history history.jsonl > chart.html
//
// measure runs the realworld `oapi-codegen-examples` task and a probe of one
// generate line, and prints one JSON row. html turns the accumulated rows
// into a page with charts and a table. See README.md for how CI uses both.
package main

import (
	"fmt"
	"os"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "oapibench:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: oapibench measure|html [flags]")
	}
	switch args[0] {
	case "measure":
		return measureCommand(args[1:], os.Stdout)
	case "html":
		return htmlCommand(args[1:], os.Stdout)
	}
	return fmt.Errorf("unknown command %q (want measure or html)", args[0])
}
