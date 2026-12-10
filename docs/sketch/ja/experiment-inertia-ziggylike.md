# Inertia v3 + React で Ziggy 的なルート参照を使う: minigo 製ルート定義の実験

対象は `examples/inertia-ziggylike`。目的は、Inertia v3 の React アプリからサーバー側の named route を Ziggy のように参照し、そのルート定義を minigo が解釈する Go ソースから作ることである。Inertia や React の学習用サンプルではなく、「動的な定義ファイルを host アプリケーションへ組み込む」minigo の利用例として作る。

## 1. 作るもの

次の要素を持つ小さなユーザー管理アプリを作る。

- Go の HTTP サーバー。Inertia protocol を話し、最初の訪問では HTML、Inertia request では page object の JSON を返す。
- React + `@inertiajs/react` v3 のクライアント。Vite で build する。
- named route の定義ファイル `web/routes.go`。普通の Go ソースとして書き、minigo が実行する。
- Ziggy 相当の route 設定。サーバーが minigo 実行結果から組み立て、最初の HTML へ埋め込む。
- クライアント側の `route(name, params)` helper。`ziggy-js` に設定を渡して URL を生成する。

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

### ルート定義

script は次の形に近い普通の Go ソースとする。

```go
package web

import "github.com/podhmo/minigo/examples/inertia-ziggylike/routes"

func Define() {
    routes.Get("home", "/", "Home")
    routes.Get("users.index", "/users", "Users/Index")
    routes.Get("users.show", "/users/{id}", "Users/Show")
}
```

host は `routes` import path を `Engine.Bind` で差し替える。script から見ると普通の package 呼び出しだが、実際には host の registry へ route を登録する。script は Go tooling でも typecheck できるようにし、example 自体の `go test ./...` でも壊れないようにする。

route には少なくとも次を持たせる。

- name: `users.show` のような Ziggy 風の名前。
- method: `GET`, `POST` など。
- pattern: Go 1.22 以降の `http.ServeMux` pattern と揃えた `/users/{id}`。
- component: Inertia page component 名。

最初の scope では GET/HEAD によるページ表示と POST による作成だけを扱う。PUT/DELETE の form method spoofing や CSRF は作らない。

### クライアント側

React 側では Ziggy の config を読み、`ziggy-js` の `route()` に渡す薄い helper を置く。

```jsx
route('users.show', { id: 1 }) // /users/1
```

`Link` の href や `router.post()` の URL 生成に使う。route 名を文字列で書くため typo は実行時エラーになる。これは Ziggy 本来の性質でもあり、TypeScript 型生成までは今回の scope に入れない。

## 3. minigo を使う意味

この例で確認したいのは、minigo が次の境界で十分に動くかである。

1. host が `Engine.Bind` で application 固有の package を供給する。
2. script が普通の Go 関数呼び出しとして route を登録する。
3. host が script の実行結果を、HTTP routing と client 向け config の両方へ再利用する。
4. ルート定義を変えたとき、host の再 build なしに server を再起動するだけで反映される。

`inspect` で AST を読む必要はない。呼び出しそのものを実行して registry に入れる方が、params や component 名の default を扱う script 側の式も自然に動く。この example は convert-define のような special form ではなく、task-run に近い host intrinsic の利用例である。

## 4. 作らないもの

- Laravel Ziggy の全機能再実装。domain route、parameter binding、route filtering、`current()` の完全互換など。
- Inertia adapter の全機能。SSR、partial reload、deferred props、merge props、prefetch、history encryption、form helper の包括対応など。
- 認証、CSRF、DB。ユーザー一覧はメモリ内データでよい。
- 本番向け frontend 配信。Vite dev server との統合は必要最小限にする。

ただし、作っている途中で見つかった minigo 側の不足は example の制約として埋め込まず、`TODO.md` に分けて記録する。

## 5. 実装の構成

```text
examples/inertia-ziggylike/
  main.go              # server entrypoint
  inertia.go           # 最小限の page object / response
  routes/              # host 側 registry と script 用 package
  web/routes.go        # minigo が実行する route 定義
  frontend/            # React + Inertia v3 + ziggy-js + Vite
  public/              # build 済み assets の出力先（生成物はコミットしない）
```

`main.go` は起動時に engine を作り、`web` package を import path ref で指定して `Define` を呼ぶ。embedded host で `./web` のような directory ref を使うと process cwd へ依存するため、module 内の script は import path ref を優先する。得た registry から `http.ServeMux` へ登録し、同じ registry から Ziggy config を作る。こうして server-side routing と client-side URL 生成が 1 つの定義を共有する。

## 6. テスト

Go 側では次を確認する。

- minigo 実行で named route が registry に入る。
- 初回 request が HTML と JSON page object を返す。
- Inertia request が JSON page object と必要な header を返す。
- Ziggy config が URI、method、parameter 名を含む。
- POST 作成が Inertia request に対して 303 を返す。

frontend の build は `npm test` 相当ではなく `npm run build` で確認する。root の `make test` では Go 側だけを対象にし、Node 依存がある example として手順は README に書く。

## 7. 評価したい不足事項

実装を通して、少なくとも次を観察する。

- bound package の Go 関数を script から自然に呼べるか。
- script 側で slice/map などの引数が必要になったとき host 側で受けやすいか。
- route 定義の変更を server 起動時に読む形で、開発ループが不快でないか。
- `http.ServeMux` の `{id}` 形式と Ziggy 側の parameter 抽出を変換なしで共有できるか。
- JavaScript 側に渡す config を JSON 化するとき、minigo 側は関係ないが host/script 境界のデータ型として困る点があるか。

## 8. 実装して分かったこと

minigo 側で進行を止める問題は出なかった。`routes.Get` / `routes.Post` のような host の Go 関数を `Engine.Bind` 経由で呼べ、script 内の helper 関数や文字列連結もそのまま動いた。host 側で duplicate route を `panic` にした場合も、server startup へ `duplicate route` を含む error として返ってきた。

一方で、次の運用上の注意が確認できた。

- directory ref は process cwd 基準である。embedded host では `./web` ではなく module 内 package の import path ref を使うのが安全である。
- `ziggy-js` の config には `defaults` が必要である。空でも `defaults: {}` がないと route 生成時に例外になる。
- Vite で chunk を `/assets/chunks/...` へ配信するなら `base: '/assets/'` を指定する。指定しない場合、modulepreload が `/chunks/...` を指す。
- 単純な `{id}` は Go の `ServeMux` と Ziggy で共有できるが、Go 側だけの wildcard 形式まで無変換で共有できるわけではない。

残っている不足は `TODO.md` に記録した。大きいものは、route 定義の hot reload がないこと、POST action の dispatch が host 側の hard-coded route name に残っていること、Inertia/Ziggy 互換の対応範囲が最小限であることである。
