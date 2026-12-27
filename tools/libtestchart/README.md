# libtestchart

Draws how many tests of pinned public libraries end under `minigo test` as they
do under `go test`. The page is the second HTML artifact of
[issue #1609](https://github.com/podhmo/minigo/issues/1609), next to the one of
[oapibench](../oapibench/README.md); every run saves a new version of it.

`.github/workflows/libtests.yml` runs the tests nightly with
[libtests](https://github.com/podhmo/minigo-usecasefuzz/tree/main/libtests),
appends the counts as one row to `history.jsonl` on the
[`libtests-data`](https://github.com/podhmo/minigo/tree/libtests-data) branch,
and redraws the page. It skips a night when neither minigo nor the libraries
changed.

## Reading it

- **Rate**: matching tests over compared tests, top-level tests only. Examples
  and fuzz targets are left out, because `minigo test` does not run them.
- **Breaks in the line**: the set of tests changed there, through an added
  library, a new version or an entry in `skip.tsv`. Rates before and after a
  break are of different tests. The table of libraries compares each one with
  its own first run.

## Running it by hand

```sh
go run ./tools/libtestchart -history tools/libtestchart/seed.jsonl > chart.html
```

`seed.jsonl` starts the history on the `libtests-data` branch and is not used
afterwards. Its last two rows are the first two nightly runs. The others were
measured on 2026-12-27 by running the same libraries under older commits.
