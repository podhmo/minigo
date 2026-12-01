package main

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os"
)

func main() {
	data, err := io.ReadAll(os.Stdin)
	if err != nil {
		panic(err)
	}
	lines := 0
	words := 0
	sc := bufio.NewScanner(bytesReader(data))
	for sc.Scan() {
		lines++
	}
	ws := bufio.NewScanner(bytesReader(data))
	ws.Split(bufio.ScanWords)
	for ws.Scan() {
		words++
	}
	fmt.Printf("%d %d %d\n", lines, words, len(data))
}

func bytesReader(b []byte) io.Reader { return bytes.NewReader(b) }
