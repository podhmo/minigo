package stdlib

import (
	"bytes"
	"crypto/rand"
	"testing"

	"github.com/podhmo/minigo/internal/runtime"
)

func TestSysrandIgnoresReplacedReader(t *testing.T) {
	orig := rand.Reader
	rand.Reader = bytes.NewReader(nil) // crypto/rand.Read would end the process
	defer func() { rand.Reader = orig }()

	s := runtime.NewByteSlice(make([]byte, 32), nil)
	if _, err := sysrandRead(nil, []runtime.Value{s}); err != nil {
		t.Fatal(err)
	}
	if b, ok := s.Bytes(); !ok || bytes.Equal(b, make([]byte, 32)) {
		t.Errorf("read %x, want random bytes", b)
	}
}
