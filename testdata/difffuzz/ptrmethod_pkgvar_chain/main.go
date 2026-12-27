package main

import (
	"fmt"
	"github.com/podhmo/minigo/testdata/difffuzz/ptrmethod_pkgvar_chain/v"
)

func main() {
	i := 1
	v.S.I()
	v.L[i].I()
	v.L[0].I()
	v.A[1].I()
	fmt.Println(v.S, v.L, v.A)
	v.V.C.I()
	v.V.L[1].I()
	v.V.P.C.I()
	v.V.P.L[0].I()
	v.V.A[i].I()
	v.V.M["a"].C.I()
	fmt.Println(v.V.C, v.V.L, v.V.P.C, v.V.P.L, v.V.A, v.V.M["a"].C)
	v.TS[0].C.I()
	v.TS[i].A[0].I()
	v.G().C.I()
	v.G().L[0].I()
	fmt.Println(v.TS[0].C, v.TS[1].A, v.V.C, v.V.L)
}
