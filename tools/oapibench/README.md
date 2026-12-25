# oapibench

Tracks how long oapi-codegen takes under minigo, and whether its output still
matches native Go. The charts and a table are an HTML artifact of
[issue #1609](https://github.com/podhmo/minigo/issues/1609); every run saves a
new version of it. The raw rows are `history.jsonl` on the
[`bench-data`](https://github.com/podhmo/minigo/tree/bench-data) branch.

`.github/workflows/oapibench.yml` runs nightly (and on demand from the Actions
tab), skipping a commit that already has a row. It fails when the output
differs from native, after recording the row. A slowdown does not fail it.

## What is measured

- **All generate lines**: the realworld task `oapi-codegen-examples` of
  [minigo-usecasefuzz](https://github.com/podhmo/minigo-usecasefuzz), as wall
  time. It depends on the runner, so read it for large changes only.
- **Ratio**: one generate line (`petstore-expanded/strict`), three times each
  with this commit and with a fixed baseline commit, alternating. The ratio of
  the medians cancels the machine's speed. The baseline is `BASELINE` in the
  workflow; keep it fixed, or the series breaks.

## Running it by hand

```sh
go run ./tools/oapibench measure -harness ../minigo-usecasefuzz/realworld \
  -src-dir /tmp/targets -baseline /tmp/baseline-minigo -baseline-commit <sha> > row.json
go run ./tools/oapibench html -history history.jsonl > chart.html
```

`-probe-only BIN` skips the harness and measures only the ratio.

`seed.jsonl` is the history from before the workflow existed (ratio only,
measured on one machine). It starts the `bench-data` branch and is not used
afterwards.
