package outputshared

import (
	"fmt"
	"testing"
)

func TestPrinter(t *testing.T) {
	started := make(chan bool)
	go func() {
		fmt.Println("tick")
		close(started)
		for {
			fmt.Println("tick")
		}
	}()
	<-started
}

func TestA(t *testing.T) { t.Log("a") }

func TestB(t *testing.T) { t.Log("b") }
