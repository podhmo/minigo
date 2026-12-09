package main

import (
	"fmt"
	"os"
)

func main() {
	key := "MINIGO_TEST_LOOKUPENV"
	if err := os.Setenv(key, "yes"); err != nil {
		panic(err)
	}
	v, ok := os.LookupEnv(key)
	fmt.Println(v, ok)
	_, ok = os.LookupEnv(key + "_ABSENT")
	fmt.Println(ok)
}
