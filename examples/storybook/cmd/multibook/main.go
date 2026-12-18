// Command multibook serves the classic app stories and the experimental
// compiled-host-boundary stories from one storybook index.
//
// The two books intentionally keep different engine setups: classic
// interprets the application package directly, while experimental binds
// experimentalhost as compiled code. Library composition joins only the
// browsing chrome; rendering still delegates to the owning book.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/podhmo/minigo"
	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/x/storybook"

	"github.com/podhmo/minigo/examples/storybook/experimentalhost"
)

func main() {
	if err := run(context.Background(), os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "multibook: %v\n", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("multibook", flag.ContinueOnError)
	classicDir := fs.String("classic", "./app", "directory of the classic story book")
	experimentalDir := fs.String("experimental", "./experimental", "directory of the experimental story book")
	addr := fs.String("http", "127.0.0.1:6008", "serve the library on this address")
	watch := fs.Bool("watch", false, "reload open preview pages whenever either book changes")
	if err := fs.Parse(args); err != nil {
		return err
	}
	lib := newLibrary(*classicDir, *experimentalDir)
	if *watch {
		if err := lib.Watch(ctx, 300*time.Millisecond); err != nil {
			return err
		}
	}
	slog.InfoContext(ctx, "serving storybook library", "addr", *addr, "classic", *classicDir, "experimental", *experimentalDir, "watch", *watch)
	fmt.Fprintf(stdout, "multibook: http://%s\n", browsableAddr(*addr))
	return http.ListenAndServe(*addr, lib.Handler())
}

func newLibrary(classicDir, experimentalDir string) *storybook.Library {
	classic := &storybook.Book{Dir: classicDir, Tag: "story"}
	experimental := &storybook.Book{Dir: experimentalDir, Tag: "story", Setup: bindExperimental}
	return &storybook.Library{Entries: []storybook.LibraryEntry{
		{Name: "classic", Book: classic},
		{Name: "experimental", Book: experimental},
	}}
}

// bindExperimental keeps the experimental lane's framework-like rendering
// compiled. The interpreted story calls only this narrow host API.
func bindExperimental(e *minigo.Engine) error {
	e.Bind("github.com/podhmo/minigo/examples/storybook/experimentalhost", map[string]runtime.Value{
		"RenderUserCard": experimentalhost.RenderUserCard,
	})
	return nil
}

func browsableAddr(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	if host == "" || host == "0.0.0.0" || host == "::" || host == "[::]" {
		host = "localhost"
	}
	return net.JoinHostPort(host, port)
}
