package internaltest

import (
	"fmt"
	"reflect"
	"testing"
)

type holder struct{ t testing.InternalTest }

// testify's suite collects its methods in this struct.
func TestInternalTest(t *testing.T) {
	var ran []string
	tests := []testing.InternalTest{}
	for _, n := range []string{"a", "b"} {
		tests = append(tests, testing.InternalTest{Name: n, F: func(t *testing.T) { ran = append(ran, t.Name()) }})
	}
	tests = append(tests, testing.InternalTest{"c", func(t *testing.T) { t.Skip() }})
	for _, x := range tests {
		t.Run(x.Name, x.F)
	}
	if got := fmt.Sprint(ran); got != "[TestInternalTest/a TestInternalTest/b]" {
		t.Error(got)
	}
}

func TestInternalTestType(t *testing.T) {
	var z testing.InternalTest
	if z.Name != "" || z.F != nil || (holder{}).t.Name != "" {
		t.Errorf("%#v is not zero", z)
	}
	rt := reflect.TypeOf(z)
	got := fmt.Sprint(rt, " ", rt.Name(), " ", rt.NumField(), " ", rt.Field(0).Type, " ", rt.Field(1).Type)
	if got != "testing.InternalTest InternalTest 2 string func(*testing.T)" {
		t.Error(got)
	}
	if _, ok := any(z).(testing.InternalTest); !ok {
		t.Error("not an InternalTest")
	}
}
