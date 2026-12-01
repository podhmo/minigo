package main

import (
	"fmt"
	"regexp"
)

func main() {
	re := regexp.MustCompile(`a+`)
	fmt.Println(re.FindString("caaat"), re.ReplaceAllString("caaat", "X"), re.MatchString("bbb"))
}
