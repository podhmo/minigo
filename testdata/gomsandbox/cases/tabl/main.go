package main

import (
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode/utf8"
)

func main() {
	r := csv.NewReader(os.Stdin)
	r.Comma = '\t'
	r.FieldsPerRecord = -1
	var rows [][]string
	for {
		row, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		rows = append(rows, row)
	}
	ncols := 0
	for _, row := range rows {
		if len(row) > ncols {
			ncols = len(row)
		}
	}
	ws := make([]int, ncols)
	for _, row := range rows {
		for i, s := range row {
			if n := utf8.RuneCountInString(s); n > ws[i] {
				ws[i] = n
			}
		}
	}
	for _, row := range rows {
		cells := make([]string, len(row))
		for i, s := range row {
			cells[i] = s + strings.Repeat(" ", ws[i]-utf8.RuneCountInString(s))
		}
		fmt.Println(strings.Join(cells, "  "))
	}
}
