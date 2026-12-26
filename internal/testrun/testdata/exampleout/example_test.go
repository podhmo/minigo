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

// TestOk still runs: the example gates no other test.
func TestOk(t *testing.T) {}
