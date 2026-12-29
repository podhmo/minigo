package main

import (
	"fmt"
	"time"
)

func main() {
	d, err := time.LoadLocation("America/Denver")
	if err != nil {
		panic(err)
	}
	for _, l := range []*time.Location{time.UTC, d} {
		time.Local = l
		for _, v := range [][2]string{{time.UnixDate, "Mon Jan  2 15:04:05 MST 2006"}, {time.RFC1123Z, "Mon, 02 Jan 2006 15:04:05 -0700"}, {time.RFC3339, "2006-01-02T15:04:05Z"}, {time.DateTime, "2006-01-02 15:04:05"}, {time.UnixDate, "Mon Jul  2 15:04:05 MDT 2006"}, {time.UnixDate, "Mon Jul  2 15:04:05 XYZ 2006"}} {
			t, err := time.Parse(v[0], v[1])
			n, o := t.Zone()
			fmt.Println(t, err, n, o, t.UTC(), t.Location() == time.Local, t.Location() == time.UTC)
		}
		t := time.Unix(0, 0)
		fmt.Println(t, t.Location(), t.Location() == time.Local)
		fmt.Println(time.UnixMilli(5), time.UnixMicro(5))
		u := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC).Local()
		fmt.Println(u, u.Location(), time.Now().Location(), time.Date(2020, 7, 1, 0, 0, 0, 0, time.Local))
		fmt.Println(u.In(time.Local), time.Local, time.Local.String())
		x, _ := time.LoadLocation("Local")
		fmt.Println(x == time.Local)
	}
}
