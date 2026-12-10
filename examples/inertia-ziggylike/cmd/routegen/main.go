// Command routegen executes the Define entrypoint of web/routes.go through
// minigo and generates only the frontend Ziggy configuration. The server uses
// the same Go route definition directly as compiled code.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"

	"github.com/podhmo/minigo"
	"github.com/podhmo/minigo/examples/inertia-ziggylike/routes"
	"github.com/podhmo/minigo/runtime"
)

func noopHandler(http.ResponseWriter, *http.Request) {}

func noopHandlers() routes.Handlers {
	h := routes.Handler(noopHandler)
	return routes.Handlers{
		Home:        h,
		UsersIndex:  h,
		UsersCreate: h,
		UsersStore:  h,
		UsersShow:   h,
	}
}

func loadDefinition(ctx context.Context, dir, ref string, handlers routes.Handlers) (*routes.Router, error) {
	router := routes.NewRouter()
	e := minigo.NewEngine(dir, minigo.WithWorkingDir(dir))
	e.Bind(reflect.TypeOf(routes.Router{}).PkgPath(), map[string]runtime.Value{
		"Handler":  minigo.HostTypeOf(routes.Handler(nil)),
		"Handlers": minigo.HostTypeOf(routes.Handlers{}),
		"Router":   minigo.HostTypeOf(routes.Router{}),
	})
	if _, err := e.Run(ctx, ref, "Define", minigo.ValueOf(router), minigo.ValueOf(handlers)); err != nil {
		return nil, err
	}
	return router, nil
}

func writeFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

func ziggyJSON(router *routes.Router) ([]byte, error) {
	ziggy, err := json.MarshalIndent(router.ZiggyConfig("http://localhost"), "", "  ")
	if err != nil {
		return nil, err
	}
	return append(ziggy, '\n'), nil
}

func webDefinitionRef(dir string) (string, error) {
	return filepath.Abs(filepath.Join(dir, "web"))
}

func generate(ctx context.Context, dir, ziggyOut string) error {
	ref, err := webDefinitionRef(dir)
	if err != nil {
		return err
	}
	router, err := loadDefinition(ctx, dir, ref, noopHandlers())
	if err != nil {
		return fmt.Errorf("run Define: %w", err)
	}
	ziggy, err := ziggyJSON(router)
	if err != nil {
		return err
	}
	if err := writeFile(filepath.Join(dir, ziggyOut), ziggy); err != nil {
		return err
	}
	return nil
}

func runMain(ctx context.Context, stderr io.Writer) int {
	if err := generate(ctx, ".", "frontend/src/generated/ziggy-routes.json"); err != nil {
		fmt.Fprintf(stderr, "routegen: %v\n", err)
		return 1
	}
	return 0
}

func main() {
	os.Exit(runMain(context.Background(), os.Stderr))
}
