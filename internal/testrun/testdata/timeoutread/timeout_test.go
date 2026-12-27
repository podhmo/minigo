package timeoutread

import (
	"net"
	"testing"
)

// TestRead waits in a host call that does not end with the process.
func TestRead(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	c, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	c.Read(make([]byte, 1))
}

func TestAfter(t *testing.T) {}
