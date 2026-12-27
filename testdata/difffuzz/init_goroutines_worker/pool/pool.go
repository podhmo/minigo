// Package pool runs jobs on a goroutine that its own initializer started.
package pool

type Job interface{ Run() string }

type FuncJob func() string

func (f FuncJob) Run() string { return f() }

type req struct {
	job   Job
	reply chan string
}

var reqs = make(chan req)

func init() {
	go func() {
		for r := range reqs {
			r.reply <- r.job.Run()
		}
	}()
}

func Do(j Job) string {
	r := req{j, make(chan string)}
	reqs <- r
	return <-r.reply
}
