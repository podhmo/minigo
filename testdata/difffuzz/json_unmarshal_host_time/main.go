package main

import (
	"encoding/json"
	"fmt"
	"time"
)

type Module struct {
	Time time.Time
}

func main() {
	var m Module
	err := json.Unmarshal([]byte(`{"Time":"2024-01-02T03:04:05Z"}`), &m)
	fmt.Println(err, m.Time.Format(time.RFC3339))
	var t time.Time
	err = json.Unmarshal([]byte(`"2024-01-02T03:04:05Z"`), &t)
	fmt.Println(err, t.Format(time.RFC3339))
	err = json.Unmarshal([]byte(`"bad"`), &t)
	fmt.Println(err != nil)
}
