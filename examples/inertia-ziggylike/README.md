# inertia-ziggylike — Inertia v3 + React with ziggylike named routes

A small user-management application demonstrating one embedding shape for
minigo: **the route table is ordinary Go source interpreted at server
startup**, while the functions it calls are host bindings that record routes
in the running Go application.

The same registry is used twice:

- to register handlers on Go's `http.ServeMux`;
- to emit a Ziggy-compatible JSON route table consumed by `ziggy-js` in the
  React client.

The client uses `@inertiajs/react` v3. The server implements only the small
Inertia protocol subset needed by this example.

## Run

```sh
cd examples/inertia-ziggylike
npm --prefix frontend install
npm --prefix frontend run build
go run . -addr 127.0.0.1:8080
```

Open <http://127.0.0.1:8080/>.

During frontend work, rebuild continuously with:

```sh
npm --prefix frontend run dev
```

Generated files under `public/assets` and `frontend/node_modules` are not
committed.

## Route definitions

`web/routes.go` is valid Go and is also the script executed by minigo:

```go
func Define() {
    routes.Get("home", "/", "Home")
    routes.Get("users.index", "/users", "Users/Index")
    routes.Get("users.create", "/users/create", "Users/Create")
    routes.Post("users.store", "/users", "")
    routes.Get("users.show", "/users/{id}", "Users/Show")
}
```

`main.go` binds the routes import path to methods of a host-side
`routes.Registry`, then calls `Define` through `Engine.Run` using the web
package's import path. An import-path ref avoids the process-cwd-sensitive
nature of directory refs in embedded hosts. Changing the route script and
restarting the server changes both server routing and the client-side route
table without changing the host binary's route registration code.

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
