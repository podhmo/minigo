package main

import (
	"encoding/json"
	"fmt"
)

type User struct {
	Name string
	Age  int
}

func main() {
	var u User
	err := json.Unmarshal([]byte(`{"Name":"taro","Age":30}`), &u)
	fmt.Println(u, err)
}
