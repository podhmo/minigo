// Command libtestchart draws how many tests of public libraries end under
// minigo as they do under go test, from the rows that the nightly library
// tests leave behind. See README.md for how CI uses it.
//
//	go run ./tools/libtestchart -history history.jsonl > chart.html
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
)

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "libtestchart:", err)
		os.Exit(1)
	}
}

func run(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("libtestchart", flag.ContinueOnError)
	history := fs.String("history", "history.jsonl", "accumulated rows, one JSON object per line")
	if err := fs.Parse(args); err != nil {
		return err
	}
	rows, err := readHistory(*history)
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return fmt.Errorf("%s has no rows", *history)
	}
	_, err = io.WriteString(stdout, renderHTML(rows))
	return err
}
