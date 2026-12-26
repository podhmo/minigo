package exampleout

import (
	"fmt"
	"testing"
)

// ExampleP would actually run under go test — the // Output: comment
// makes skipping it a divergence, so the suite reports it and fails.
func ExampleP() {
	fmt.Println("hello")
	// Output: hello
}

// ExampleLower runs as well: go/doc ignores the case of the marker.
func ExampleLower() {
	fmt.Println("hello")
	// output: hello
}

// ExampleNotLast does not run: only the last comment counts.
func ExampleNotLast() {
	// Output: hello
	fmt.Println("hello")
	// done
}

// TestOk still runs: the example gates no other test.
func TestOk(t *testing.T) {}
