# Inertia v3 + React で Ziggy 的なルート参照を使う: minigo 製ルート定義の実験

対象は `examples/inertia-ziggylike`。目的は、Inertia v3 の React アプリからサーバー側の named route を Ziggy のように参照し、そのルート定義を普通の Go ソースとして server と generator で共有することである。server は compile 済みの route 定義を直接呼び、generator は同じ定義を minigo で実行して JavaScript 側の route table だけを生成する。Inertia や React の学習用サンプルではなく、「1 つの Go 定義を compiled code と interpreted generator の両方から使う」minigo の利用例として作る。

Ziggy は Laravel の named route を JavaScript 側へ公開するための仕組みである。サーバー側の route 定義を JSON などの設定として client へ渡し、`ziggy-js` の `route(name, params)` で URL を生成する。これにより、React 側に `/users/1` のような文字列を直接書かず、`route('users.show', { id: 1 })` のように route 名と parameter から URL を組み立てられる。この example で作るのは Laravel の Ziggy そのものではなく、この「サーバー側 route 定義を client 側の URL 生成へ共有する」考え方と `ziggy-js` の config/client だけを借りた小さな仕組みである。

## 1. 作るもの

次の要素を持つ小さなユーザー管理アプリを作る。

- Go の HTTP サーバー。Inertia protocol を話し、最初の訪問では HTML、Inertia request では page object の JSON を返す。
- React + `@inertiajs/react` v3 のクライアント。Vite で build する。
- named route の定義ファイル `web/routes.go`。普通の Go ソースとして書き、entrypoint の `Define` を minigo が実行する。
- `go generate` で動く generator。route script を実行し、Vite へ入力される Ziggy compatible な JSON だけを生成する。
- クライアント側の `route(name, params)` helper。生成済み config を `ziggy-js` に渡して URL を生成する。

名前は `inertia-ziggylike` とする。`inertia-ziggy` や `ziggy` だけでは Laravel 向け Ziggy そのものの example に見え、`spa-routes` では Inertia v3 への依存が見えないためである。内部では `ziggy-js` の config 形式と client を利用するが、この example が作る仕組みは Ziggy 風の route 共有であって、Ziggy の完全な再実装ではない。

## 2. 必要なもの

### サーバー側

Inertia v3 の最小限の server adapter が必要である。

- page object: `component`, `props`, `url`, `version`, `encryptHistory`。
- 初回 request: `<div id="app">` と page object を持つ `<script type="application/json">` を含む HTML。
- `X-Inertia: true` の request: page object の JSON、`X-Inertia: true`、`Vary: X-Inertia`。
- POST 後の遷移: Inertia request では `303 See Other` を返し、client に GET させる。
- asset version: build 済みの entrypoint の hash とし、未 build 時は `dev` とする。

完全な adapter（partial reload、deferred props、SSR、history encryption など）は作らない。example の関心は、ページデータの豊富さではなくルート生成の境界である。

### ルート定義と生成

script は次の形に近い普通の Go ソースとする。`Define` が generator から呼ばれる entrypoint である。

```go
package web

import "github.com/podhmo/minigo/examples/inertia-ziggylike/routes"

func Define(router *routes.Router, handlers routes.Handlers) {
    router.Get("home", "/", handlers.Home)
    router.Get("users.index", "/users", handlers.UsersIndex)
    router.Post("users.store", "/users", handlers.UsersStore)
    router.Get("users.show", "/users/{id}", handlers.UsersShow)
}
```

`cmd/routegen` は `Define` の引数に実際の `*routes.Router` と、生成時には使われない noop handler を集めた `routes.Handlers` を渡す。`routes` package の bind path は文字列定数ではなく `reflect.TypeOf(routes.Router{}).PkgPath()` から取る。`Router.Get` / `Router.Post` は `http.ServeMux` へ handler を登録すると同時に、method、name、pattern、action を registry へ記録する。generator は registry の route metadata だけを読み、`frontend/src/generated/ziggy-routes.json` として Vite が bundle する client-side route table を生成する。Go 側の route 登録 code は生成しない。

これにより URL、method、route name、action の対応は `web/routes.go` だけに書ける。host 側に route name を key にした並行した dispatch table は作らない。script は Go tooling でも typecheck できるようにし、example 自体の `go test ./...` でも壊れないようにする。

route には少なくとも次を持たせる。

- name: `users.show` のような Ziggy 風の名前。
- method: `GET`, `POST` など。
- pattern: Go 1.22 以降の `http.ServeMux` pattern と揃えた `/users/{id}`。
- action: 実際の HTTP handler。server は compiled code として `handlers` の field を登録し、generator は action の中身を見ずに route metadata だけを読む。

最初の scope では GET/HEAD によるページ表示と POST による作成だけを扱う。PUT/DELETE の form method spoofing や CSRF は作らない。

### クライアント側

React 側では生成済みの Ziggy config を import し、実行時の `window.location.origin` だけを補って `ziggy-js` の `route()` に渡す薄い helper を置く。

```jsx
route('users.show', { id: 1 }) // /users/1
```

`Link` の href や `router.post()` の URL 生成に使う。route 名を文字列で書くため typo は実行時エラーになる。これは Ziggy 本来の性質でもあり、TypeScript 型生成までは今回の scope に入れない。

## 3. minigo を使う意味

この例で確認したいのは、minigo が次の境界で十分に動くかである。

1. host が `Engine.Bind` で application 固有の型を供給する。
2. script が普通の Go の method call として route を登録し、host 由来の handler 値をそのまま結び付ける。
3. generator が script から受けた宣言を client 向け config へ変換し、server の compiled registration と一致させる。
4. route 定義を変えたとき、`go generate` と frontend build を同じタイミングで実行すれば generated artifacts が更新される。

`inspect` で AST を読む必要はない。呼び出しそのものを実行して router に入れる方が、base path の連結や handler の受け渡しを含む script 側の式も自然に動く。この example は convert-define のような special form ではなく、build-time codegen の入力を minigo で実行する利用例である。

## 4. 作らないもの

- Laravel Ziggy の全機能再実装。domain route、parameter binding、route filtering、`current()` の完全互換など。
- Inertia adapter の全機能。SSR、partial reload、deferred props、merge props、prefetch、history encryption、form helper の包括対応など。
- 認証、CSRF、DB。ユーザー一覧はメモリ内データでよい。
- 本番向け frontend 配信。Vite dev server との統合は必要最小限にする。

ただし、作っている途中で見つかった minigo 側の不足は example の制約として埋め込まず、`TODO.md` に分けて記録する。

## 5. 実装の構成

```text
examples/inertia-ziggylike/
  main.go                              # server entrypoint
  generate.go                          # go:generate directive
  cmd/routegen/                        # minigo を使う generator
  inertia.go                           # 最小限の page object / response
  routes/                              # host 側 registry と script 用 package
  web/routes.go                        # minigo が実行する route 定義
  frontend/src/generated/ziggy-routes.json  # generated client route table (committed)
  frontend/                            # React + Inertia v3 + ziggy-js + Vite
  public/                              # build 済み assets の出力先（生成物はコミットしない）
```

`make build` は `go generate ./...` を先に実行し、そのあと `npm --prefix frontend run build` を実行する。これにより minigo script の解釈と Vite build が同じ生成タイミングに揃う。generated JSON は commit し、frontend build が generation 順序へ強く依存しないようにする。server は `web` package を import し、compiled な `web.Define` に実際の handler を渡す。route 定義を変えたときは `make generate` または `make build` で client 側の route table を再生成する。

## 6. テスト

Go 側では次を確認する。

- minigo が entrypoint の `Define` を実行し、route 登録を generator が読める。
- duplicate route が generator の error になる。
- server が compiled な `web.Define` から期待する route name、method、pattern、action を登録する。
- 初回 request が HTML と JSON page object を返す。
- Inertia request が JSON page object と必要な header を返す。
- Ziggy config が URI、method、parameter 名を含む。
- POST 作成が Inertia request に対して 303 を返す。

frontend の build は `npm test` 相当ではなく `npm run build` で確認する。root の `make test` では Go 側だけを対象にし、Node 依存がある example として手順は README に書く。

## 7. 評価したい不足事項

実装を通して、少なくとも次を観察する。

- bound package の Go 関数を script から自然に呼べるか。
- host の struct や function value を script 経由で別の host 関数へ受け渡せるか。
- script 側で slice/map などの引数が必要になったとき host 側で受けやすいか。
- codegen 入力として route 定義を変更したとき、`go generate` を挟む開発ループが不快でないか。
- `http.ServeMux` の `{id}` 形式と Ziggy 側の parameter 抽出を変換なしで共有できるか。
- JavaScript 側に渡す config を JSON 化するとき、minigo 側は関係ないが host/script 境界のデータ型として困る点があるか。

## 8. 実装して分かったこと

`routes.Handlers` の host struct を `Define` の引数に渡し、その field の function value を script 経由で `Router` へ戻す形は動いた。おかげで POST action 用の並行した dispatch table は不要になった。script 内の helper 関数や文字列連結もそのまま動く。host 側で duplicate route を `panic` にした場合も、generator へ `duplicate route` を含む error として返ってきた。

一方、host object の method が named func 型の引数を持つ場合、script 経由で戻ってきた host function value をその型へ変換できない問題が minigo 側にあった。`internal/hostbridge` で boxed host func を target func type へ渡せるように修正し、regression test を追加した。この修正があるため `Router.Get(..., action routes.Handler)` は型付きのままにできる。

一方で、次の運用上の注意が確認できた。

- directory ref は process cwd 基準である。今回の generator では `web` へ渡す ref を absolute path へ変換している。汎用の embedded host では module 内 package の import path ref を使う方が安全である。
- `ziggy-js` の config には `defaults` が必要である。空でも `defaults: {}` がないと route 生成時に例外になる。
- Vite で chunk を `/assets/chunks/...` へ配信するなら `base: '/assets/'` を指定する。指定しない場合、modulepreload が `/chunks/...` を指す。
- 単純な `{id}` は Go の `ServeMux` と Ziggy で共有できるが、Go 側だけの wildcard 形式まで無変換で共有できるわけではない。

残っている不足は `TODO.md` に記録した。大きいものは、route 定義変更時に generation と server restart が必要なことと、Inertia/Ziggy 互換の対応範囲が最小限であることである。
