package main

import (
	"bytes"

	"example.com/lib"
)

// BytesSplitSeq ranges a host iter.Seq directly — bytes.SplitSeq's result
// arrives boxed as a host func value rather than as an intrinsic seq.
func BytesSplitSeq() string {
	out := ""
	for line := range bytes.SplitSeq([]byte("a\nb"), []byte("\n")) {
		if out != "" {
			out += "|"
		}
		out += string(line)
	}
	return out
}

// HostSeq2 ranges a host iter.Seq2 through its two loop variables.
func HostSeq2() int {
	sum := 0
	for k, v := range lib.Pairs() {
		sum += len(k) + v
	}
	return sum
}

// HostSeqBreak proves yield's false result reaches the host producer: the
// infinite sequence must stop when the loop body breaks.
func HostSeqBreak() int {
	sum := 0
	for v := range lib.Naturals() {
		if v == 3 {
			break
		}
		sum += v
	}
	return sum
}
