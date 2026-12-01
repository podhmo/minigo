package main

import (
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

func main() {
	if len(os.Args) < 3 || os.Args[1] != "-f" {
		usage()
	}
	var cols []int
	for _, s := range strings.Split(os.Args[2], ",") {
		n, e := strconv.Atoi(s)
		if e != nil {
			usage()
		}
		cols = append(cols, n-1)
	}
	r := csv.NewReader(os.Stdin)
	r.FieldsPerRecord = -1
	w := csv.NewWriter(os.Stdout)
	for {
		row, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		out := make([]string, len(cols))
		for i, c := range cols {
			if c < len(row) {
				out[i] = row[c]
			}
		}
		if err := w.Write(out); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func usage() { fmt.Fprintln(os.Stderr, "usage: csvcut -f 1,3"); os.Exit(2) }
