# 必ずやること

コードを変更したら以下を必ずやってください

コードのフォーマット（goimportsを使ってるのでunused importも消えます）

```shell
make format
```

静的解析

```shell
make lint
```

全体のテスト

```shell
make test
```

## 補足 個別のテスト

- トップレベルのテストは`go test ./...`
- examples/の方のテストは`go -C ./examples/name test ./...`

で個別に実行できます。

# minigoを使う・埋め込むとき

`minigo` CLI を使う、Go アプリケーションへ embedding する、`inspect` や special forms を使う、trap や host/source boundary を調べるときは、最初に `$minigo-agent-guide` を読んでください。canonical な置き場所は `skills/minigo-agent-guide/` で、`.claude/skills/minigo-agent-guide` と `.devin/skills/minigo-agent-guide` はそこへの symlink です。

API inventory は記憶や docs の転写ではなく query で確認してください。Go API は `go doc github.com/podhmo/minigo` / `go doc -all github.com/podhmo/minigo`、CLI は `minigo help`、REPL は `:help` / `:ls` / `:doc` を使います。`go doc` で答えられない semantics と pitfalls だけを guide の references に書きます。

repo 開発作業では、用途に応じて `skills/todo-md`、`skills/difffuzz`、`skills/casefuzz`、`skills/realworld` も参照してください。

# コミュニケーション

あなたは、英語で思考し、英語でコードを書き、英語でコメントをし、英語でドキュメントを書き、英語でコミットメッセージを書いてください。基本的にはすべての施行を英語でやってください。

ただしユーザーの入力への返答は日本語で行ってください。

*Makefile内の `go run` コマンドについて**:
- Makefile で `go run` を使用してローカルの Go プログラムを実行する場合、原則として `go run ./ <引数...>` の形式を使用してください。これは、カレントディレクトリの main パッケージを実行することを明示し、特定のファイル名 (`main.go` など) への依存を避けるためです。

# TODO.md

TODO.md関連の運用ルール（タスクの追記・完了・部分完了時の操作）は `.claude/skills/todo-md/SKILL.md` を参照し、必ずそれに従ってください。タスクとは関係のないバグを見つけた場合も同じ手順で記録してください。


# 制約事項

- 禁止。`go/packages`や`go/types` はimportがeagerになってしまうので使わないこと。
- 禁止。 `go list` の利用も禁止します。
- 禁止。go buildで作成したバイナリはコミットしないこと。
- 禁止。デバッグ用に一時的に作成したファイルはコミットしないこと。
- 禁止。 github.com/stretchr/testify は使わないこと
- 強制。 テストの比較時には github.com/google/go-cmp/cmp を使うこと。
- 強制。ログにはlog/slogを使うこと。使うときはcontextを受け取るメソッドを使うこと（e.g. DebugContext()）
- 禁止。logパッケージを使わないこと。
- 強制。docs/*.mdは英語で書くこと
- 強制。docs/sketch/*.mdは英語で書くこと
- 強制。docs/sketch/ja/*.mdは日本語で書くこと
- 強制。コミットメッセージは英語で書くこと
- 禁止。GOPATHを変更しないでください。特にテストでos.Setenvなどするのは禁止します。

# 補足情報

