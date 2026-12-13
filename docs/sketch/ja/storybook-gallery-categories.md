# storybook の gallery 表示とカテゴリー分け

対象 issue: [#1526](https://github.com/podhmo/minigo/issues/1526)

## 背景

storybook には少なくとも 2 つの使い方が混在している。

1. **gallery / overview**: 画面や部品の代表的な見た目を俯瞰する。CSS・レイアウトの調整中に「だいたいどう見えるか」を辿る用途。
2. **test set**: 空状態、エラー、長文、境界幅、fragment、POST partial などの状態を網羅し、回帰や確認漏れを防ぐ用途。

`go-classic-mpa-sample` の zatudan storybook は 2026-12-13 時点で 65 story・21 render group ある。現在の index は render 関数名ごとの group がアルファベット順に平たく並ぶため、auth・comment・discussion・issue・pull request が混ざった長い一覧になる。さらに handler story は group を持たず末尾に寄せられ、fragment story はページの render group に混ざる。test set としては有用だが、gallery として見るには代表状態と edge case が区別できない。

## 決定

Story の形は増やさない。既存の 2 種類のままとする。

- `func StoryXxx()` — print story
- `func StoryHttpXxx(w http.ResponseWriter, r *http.Request)` — handler story

表示上の意味だけを doc comment の marker で宣言する。

```go
// StoryIssueList renders the issue list with several issues.
//
//storybook:category issues
//storybook:gallery
//storybook:rendergroup renderIssueList
func StoryIssueList() { ... }
```

### `//storybook:gallery`

- story を curated な overview 集合に入れる boolean marker。
- rendering 規則・story の kind・`Check` の対象は変えない。
- gallery は「test set の中の代表部分集合」であり、test set から除外する印ではない。したがって逆方向の `//storybook:testset` marker は用意しない。
- print/handler どちらにも付けられる。iframe に埋め込めない handler story の扱いは従来どおり別タブリンクのままとする。
- 引数を取らない。重複した場合は discovery error とする。

### `//storybook:category <name>`

- sidebar 上のカテゴリー名を宣言する。`<name>` は trim した残り全体で、空白を含めてよい。
- category は render function の group とは直交する。group は引き続き variants grid の単位で、category は navigation の単位である。
- 名前から自動推導しない。`renderIssue*` のような prefix 規則はアプリケーション固有であり、minigo が意味を決めない。
- 1 story につき 1 つだけ指定できる。空・重複は discovery error とする。
- print/handler どちらにも付けられる。handler story でも rendergroup marker は無効だが、category/gallery marker は有効とする。
- 未知の `//storybook:*` marker は無視する。古い storybook が新しい marker 付きの story を読んだとき、将来の拡張だけで discovery が落ちないようにするため。既知 marker の malformed な使い方は従来どおり error にする。

## index の見た目

sidebar の階層は次の形にする。

```text
stories 65
[gallery 12] [all 65]

issues                                    18
  renderIssueList                          7  grid ⤒
    StoryIssueList                  gallery
    StoryIssueListEmpty
    StoryIssueListPaged
  renderIssueDetail                       10  grid ⤒
    StoryIssueDetail                gallery
    StoryIssueDetailEmpty

discussions                               12
  renderDiscussionList                     2  grid ⤒
    StoryDiscussionList             gallery

pull requests                              8
shared                                     7
http                                      20
```

- book が複数ある Library では従来の book lane を最上位に保ち、その中に category を並べる。単一 book では lane を出さず、category が最上位になる。
- category は折りたたみ可能な section とし、件数を表示する。並び順はカテゴリー名順、未分類は `other` として末尾に置く。
- category の中では従来どおり render function group と story を並べる。group を持たない story は category 内の flat な領域に置く。
- gallery marker のある story が 1 つでもあるとき、index は既定で gallery view を開く。nav 上部に `gallery <件数>` / `all <件数>` の切替を出す。
- `all` view では gallery story に小さな `gallery` badge を出す。gallery view では marker のない storyを一覧から外す。
- 初期選択は、gallery view では最初の gallery print story、それ以外では従来どおり最初の print storyとする。
- 状態は `?view=gallery|all` に入れ、既存の `?s=` `?g=` `?w=` `?q=` と一緒に round-trip させる。static export でも client-side に同じ切替を行う。
- filter は現在の view の中に適用する。gallery view の filter で marker のない edge case を勝手に出さない。検索対象には category 名も含める。

## zatudan への適用方針

初回の category は画面領域ではなく、確認したいまとまりで付ける。

| category | 対象例 |
|---|---|
| `issues` | issue list/detail/form/delete、issue comment fragment |
| `discussions` | discussion list/detail/form/delete、discussion comment/reply fragment |
| `pull requests` | pull list/detail/form/files/merge |
| `shared` | auth、workspace、labels、error、共有 comment edit/delete |
| `http` | `StoryHttp*` の routing/partial/status/header 検証 story |

初回の gallery は代表画面に絞る。例えば `StoryIssueList`、`StoryIssueDetail`、`StoryIssueFormNew`、`StoryDiscussionList`、`StoryDiscussionDetail`、`StoryPullList`、`StoryPullDetail`、`StoryLabels`、`StoryAuthLogin` などである。empty/error/long/moderated/fragment/partial の story は test set に残し、gallery には入れない。

## 否定した案

- **代表 story の命名規則で推導する**: `StoryIssueList` が代表かどうかは命名だけから分からず、誤って edge case を gallery に入れる。宣言を見れば分かる marker にする。
- **`//storybook:testset` を追加する**: test set は story 全体であり、gallery はその代表部分集合にすぎない。ほとんどの storyへ重複した marker を付けることになり、情報量が低い。
- **category で group を置き換える**: category は issue/discussion のような領域で、group は同じ render 関数の状態違いである。grid は group 単位で意味を持つので両方残す。
- **directory や file 単位の marker にする**: zatudan は複数領域の story を `internal/web/story_pages.go` に集めている。ファイル分割を強制せず、story ごとに宣言できる必要がある。
- **render 関数名から category を自動推導する**: `renderIssueList` → `issues` のような規則は zatudan では成立しても一般則ではない。minigo は明示的な表示名だけを扱う。
- **gallery story を別 kind にする**: render 経路は同じで、一覧への出し方だけが違う。kind を増やすと `Render`・`Check`・`StoryHttp` 判定へ不要な分岐を持ち込む。

## 実装後に確認すること

1. zatudan の storybook で category によって issues/discussions/pull requests/shared/http に分かれ、65 story の一覧が領域ごとに辿れること。
2. gallery view で代表画面だけに絞られ、all view で従来の test set 全体に戻ること。
3. filter・幅切替・variants grid・static export が `view` を壊さないこと。
4. handler story が引き続き別タブで開き、category だけは sidebar に反映されること。
5. marker を付けない既存 book では見た目と選択動作が変わらないこと。
