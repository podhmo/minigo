# 必ずやること

コード変更後は `make format`（goimportsによりunused importも除去）→ `make lint` → `make test` を実行する。個別テストはrootが `go test ./...`、examplesが `go -C ./examples/name test ./...`。

# minigoを使う・埋め込むとき

`minigo` CLI利用、Goアプリケーションへのembedding、`inspect`/special forms利用、trap/host/source boundary調査では最初に `$minigo-agent-guide` を読む。canonicalは `skills/minigo-agent-guide/`、`.claude/skills/minigo-agent-guide` と `.devin/skills/minigo-agent-guide` はsymlink。

API inventoryは記憶やdocsの転写ではなくqueryで確認する。Go APIは `go doc github.com/podhmo/minigo` / `go doc -all github.com/podhmo/minigo`、CLIは `minigo help`、REPLは `:help` / `:ls` / `:doc`。`go doc`で答えられないsemantics/pitfallsだけをguideのreferencesに書く。repo開発では用途に応じて `skills/{todo-md,difffuzz,casefuzz,realworld}` も参照する。

# TODO.md

追記・完了・部分完了の運用は `.claude/skills/todo-md/SKILL.md` に必ず従う。タスクと関係ないバグも同じ手順で記録する。

# 制約事項

- 禁止: `go/packages` / `go/types`（importがeagerになる）、`go list`、`go build`で作成したバイナリやデバッグ用一時ファイルのコミット、`github.com/stretchr/testify`、`log`パッケージ、GOPATH変更（特にテストでの`os.Setenv`）
- 強制: テスト比較は `github.com/google/go-cmp/cmp`。ログは `log/slog` のcontextを受け取るmethod（例: `DebugContext()`）。`docs/*.md`と`docs/sketch/*.md`は英語、`docs/sketch/ja/*.md`は日本語。コミットメッセージは英語。
- MakefileでローカルのGoプログラムを`go run`するときは原則 `go run ./ <引数...>`。カレントディレクトリのmain package実行を明示し、`main.go`などのファイル名依存を避けるため。
