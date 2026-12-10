# inertia-ziggylike — Inertia v3 + React with ziggylike named routes

A small user-management application demonstrating one embedding shape for
minigo: **the route table is ordinary Go source shared by the compiled server
and a generator**. The server calls the route definition directly. At the same
stage of the build as the Vite frontend bundle, `go generate` invokes the
script's `Define` entrypoint through minigo to read the same table.

The same route declarations are used twice:

- as compiled Go code registering handlers on `http.ServeMux`;
- as a generated Ziggy-compatible JSON route table bundled into the React
  client and consumed by `ziggy-js`.

The client uses `@inertiajs/react` v3. The server implements only the small
Inertia protocol subset needed by this example.

## Run

```sh
cd examples/inertia-ziggylike
npm --prefix frontend install
make build
go run . -addr 127.0.0.1:8080
```

`make build` runs `go generate ./...` before `npm --prefix frontend run build`.
Open <http://127.0.0.1:8080/>.

During frontend work, rebuild continuously with:

```sh
npm --prefix frontend run dev
```

Generated files under `public/assets` and `frontend/node_modules` are not
committed. `frontend/src/generated/ziggy-routes.json` is a committed generated
file so the frontend build and tests do not depend on generation order; re-run
`make generate` after editing `web/routes.go`.

## Route definitions

`web/routes.go` is valid Go and is also the script executed by minigo:

```go
func Define(router *routes.Router, handlers routes.Handlers) {
    router.Get("home", "/", handlers.Home)
    router.Get("users.index", "/users", handlers.UsersIndex)
    router.Get("users.create", "/users/create", handlers.UsersCreate)
    router.Post("users.store", "/users", handlers.UsersStore)
    router.Get("users.show", "/users/{id}", handlers.UsersShow)
}
```

`cmd/routegen` calls this `Define` entrypoint through `Engine.Run` using an
absolute directory ref for the web package. Generation only reads the
registered route metadata and writes `frontend/src/generated/ziggy-routes.json`, the client-side route
table bundled by Vite. It does not generate Go route-registration code.

At runtime the server imports the same `web` package and calls its compiled
`Define` directly with real handlers. The router object records the same
declarations, so handlers such as redirect creation can use
`Lookup("users.show")` instead of duplicating path strings.
The mapping from method+path+name to the real HTTP handler lives in the route
script rather than in a parallel host dispatch table. The routes binding path
is derived with `reflect.TypeOf(routes.Router{}).PkgPath()` instead of a
duplicated string constant.

Path parameters use the overlapping syntax shared by Go 1.22+ `ServeMux` and
Ziggy: `/users/{id}`.

## Inertia subset

Implemented:

- initial HTML response with `<script type="application/json" data-page="app">`;
- JSON page responses for `X-Inertia: true` requests;
- `X-Inertia`, `Vary: X-Inertia`, and basic `X-Inertia-Version` mismatch
  handling (`409` + `X-Inertia-Location`);
- `303 See Other` redirects after POST.

Not implemented: SSR, partial reloads, deferred/merge/once props, prefetch,
history encryption, CSRF, method spoofing, persistent sessions, and the full
Laravel Ziggy feature set. This is an example boundary for minigo, not a
production Inertia adapter.

## Test

```sh
cd examples/inertia-ziggylike
go test ./...
npm --prefix frontend run build
```
