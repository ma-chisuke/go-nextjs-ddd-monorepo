# テンプレートの新しいバージョンを取り込む

テンプレートから作ったプロジェクトは、テンプレートの新しいバージョンを `make template-update` で取り込む（TPL-0029）。
このコマンドは、テンプレートのコピーを2つ初期化する。1つはプロジェクトが今いるバージョン、もう1つは取り込むバージョンで、どちらもそのバージョン自身の `make init` を、プロジェクトが渡した引数で動かす。
コマンドは、2つの差分を3方向マージでリポジトリに当てる。プロジェクトが変えたところは残る。プロジェクトとテンプレートの両方が同じ行を変えたところには、衝突が残る。衝突は人が解決する。
このガイドでは、いつ更新するか、コマンドの動かし方、残ったものの解決のしかた、更新の取り消し方を説明する。

## いつ更新するか

リリースが出るたびに取り込む。
多くのリリースをまたぐ大きな更新では、すべての変更を1度にマージするので、衝突の解決が難しくなる。
始める前に、テンプレートの `CHANGELOG.md` で、今のバージョンから新しいバージョンまでの項目を読む。
リリースが互換性を壊す変更と記すのは、プロジェクトが自分のファイルを変えるまで `make check` が失敗する場合か、決定記録が成り立たなくなる場合である（TPL-0028、TPL-0029）。その項目に、何をすればよいかが書いてある。

## 更新を動かす

先に、手元の変更をコミットするか stash する。作業ツリーに変更があると、コマンドは断る。更新を `git reset --hard` で取り消せるようにするためである。

```sh
make template-update VERSION=<tag> DRY_RUN=1   # 変わるものを表示するだけで、何も書かない
make template-update VERSION=<tag>             # 作業ツリーとインデックスに書く
```

| 変数 | 意味 |
|---|---|
| `VERSION` | 取り込むテンプレートのタグか、コミット。 |
| `DRY_RUN=1` | 変わるパスと衝突を表示し、何も書かない。ドライランは、作業ツリーに変更があっても動き、`HEAD` を読む。 |
| `MODULE`、`NAME`、`KEEP_SAMPLES=1` | `make init` の引数。`.template-origin.toml` に引数がないときに、1度だけ渡す（「以前のプロジェクトの最初の更新」を参照）。記録にある引数より優先する。 |
| `TEMPLATE` | テンプレートを取得する場所。記録の `url` とは別の場所で、フォーク、ミラー、手元のクローンなど。 |
| `FROM` | プロジェクトの元になったテンプレートのタグかコミット。コマンドがそれを見つけられないときに渡す（「出発点にできないもの」を参照）。 |

更新は、テンプレートのコードを実行する。それぞれのバージョンが固定した Go をインストールし、それぞれの init をビルドして動かす。バージョンは、信頼できるテンプレートからだけ取り込む。最初の更新の前に、`.template-origin.toml` の `url` を読んで確かめる。

コマンドは、次の手順で動く。

1. `.template-origin.toml` の `url` から、テンプレートのデフォルトブランチとタグを取得する。置く先は、作業ツリーの外の一時ディレクトリである。
2. プロジェクトが今いるバージョンを見つける。記録の `commit` がそれである。GitHub がテンプレートから作ったリポジトリでは、そこにリポジトリ自身の最初のコミットが書いてあり、テンプレートはそのコミットを持たない。そのときは、記録の `tree` からテンプレートのコミットを見つける。
3. 2つのバージョンをチェックアウトし、それぞれの init をビルドする。使う Go は、そのバージョンが `mise.toml` で固定したものである。init は、記録の表 `[init]` にある引数で動かす。
4. 2つの結果の差分を、`git merge-tree` で `HEAD` のツリーにマージする。
5. 結果を作業ツリーとインデックスに書く。衝突は、`git merge` と同じようにインデックスに残す。`.template-origin.toml` には新しいバージョンを書く。コミットはしない。

待つのは、テンプレートの取得（2026年12月には約 6 MB）である。バージョンが固定した Go を mise がまだインストールしていなければ、その Go のダウンロード（数十 MB）も待つ。
init のビルドにネットワークは要らない。init は標準ライブラリしか使わない。
Go がそろい、テンプレートが手元のクローンにあるとき、v0.2.0 から後のコミットへのプロジェクトの更新は、ノートパソコンで約5秒かかった。

コマンドは、テンプレートの新しい内容になったパス、衝突、次にすることを表示する。

```text
Took the template from v0.2.0 (ffbd869) to v0.3.0 (1a2b3c4) into the working tree and the index. Nothing is committed.

These paths took the new content of the template (398):
  modified  Makefile
  added     tools/scripts/template-update.sh
  modified  .template-origin.toml  (version 0.3.0, commit 1a2b3c4…)

These paths have conflicts: both the repository and the template changed them (1):
  docs/guides/deploy.md:42: [template-update/conflict] CONFLICT (content): Merge conflict in docs/guides/deploy.md

Next:
  1. Resolve each conflict, then mark it resolved: git add <file>, or git rm <file>. …
  2. These lockfiles and generated files changed: pnpm-lock.yaml. Merge none by hand: …
  3. Run make setup, then make check. Then commit: git commit --message "chore: take the template at v0.3.0"
To undo the update: git reset --hard
```

衝突が残らなかったとき、またはドライランが終わったとき、コマンドの終了ステータスは 0 である。衝突が残ったときは 1 である。断ったときと失敗したときは 2 で、そのときは何も変えていない。

## それぞれのファイルに起きること

| 場合 | 結果 |
|---|---|
| テンプレートがファイルを変え、プロジェクトは変えていない | ファイルは新しい内容になる。 |
| プロジェクトがファイルを変え、テンプレートは変えていない | ファイルはプロジェクトの変更を保つ。 |
| 両方がファイルの別々の行を変えた | 両方の変更がマージされる。 |
| 両方が同じ行を変えた | 衝突になり、ファイルに印が入る。 |
| テンプレートがファイルを足した | ファイルが足される。プロジェクトに同じ名前のファイルがあれば、衝突になる。 |
| プロジェクトが変えていないファイルを、テンプレートが消した | ファイルは消える。 |
| プロジェクトが変えたファイルを、テンプレートが消した | 衝突になる。プロジェクトのファイルは残る。`git rm` で消え、`git add` で残る。 |
| テンプレートが変えたファイルを、プロジェクトが消した | 衝突になる。作業ツリーにはテンプレートのファイルがある。`git rm` で消したままにできる。 |
| テンプレートがファイルの名前を変えた | Git が名前の変更を追い、プロジェクトの変更もファイルと一緒に移る。 |
| プロジェクトがファイルの名前を変えた | Git が名前の変更を追い、テンプレートの変更は新しい場所に入る。 |
| テンプレートがファイルを実行可能にした、または実行可能でなくした | 内容と同じように、モードが変わる。 |
| 両方が変えたバイナリファイル | 印のない衝突になる。プロジェクトのファイルが残り、`git checkout --theirs` でテンプレートのファイルになる。 |
| 見本のように、`make init` が取り除いたファイル | 何も起きない。どちらのコピーにもない。 |
| プロジェクトが足したファイル | テンプレートが同じ名前のファイルを足さない限り、何も起きない。 |
| ロックファイルと生成物 | ほかのファイルと同じである。次の節を参照。 |

Git が名前の変更を追うのは、古いファイルと新しいファイルが十分に似ているときである。既定では、内容の半分が同じであればよい。
スターターファイルは、`make init` がテンプレートのファイルの代わりに書くファイルである（TPL-0026）。更新は、テンプレートがスターターファイルに加えた変更を、プロジェクトのスターターファイルに適用する。
init は、見本を持つコミットをスターターファイルに書く。記録はそのコミットを表 `[starter]` に持ち、更新は両方のコピーにそのコミットを渡す。そのため、その行は変わらない。

## 衝突を解決する

`git status` は、衝突をマージされていないパスとして示す。すべて解決するまで、`git commit` は断る。
印のあるファイルでは、`<<<<<<< project` と `|||||||` の間がリポジトリの行である。`|||||||` と `=======` の間が古いバージョンのテンプレートの行で、`=======` と `>>>>>>> template-<version>` の間が新しいバージョンのテンプレートの行である。
ファイルをプロジェクトが必要とする形に直し、印を消して、`git add <file>` を実行する。

- `git checkout --theirs <file>` は、新しいバージョンのテンプレートのファイルを取る。`git checkout --ours <file>` は、リポジトリのファイルを取る。そのあと `git add <file>` で、解決したことにする。
- プロジェクトのものでないテンプレートのファイルを、プロジェクトが変えていた場合（「どのパスが誰のものか」を参照）は、テンプレートの変更を取る。そのうえで、プロジェクトに必要なことをもう一度当てる。その必要は、フィードバックとしてテンプレートに送る（[ガイド](template-feedback.ja.md)）。
- 衝突がプロジェクトのファイルにあるなら、プロジェクトの内容を保つ。テンプレートからは、リリースノートが求めることだけを取る。

## ロックファイルと生成物

どれも手でマージしない。
衝突があれば、`git checkout --theirs <file>` でテンプレートのファイルを取る。そのあと、更新がマージした正から、道具にもう一度書かせる。

| ファイル | コマンド |
|---|---|
| `pnpm-lock.yaml` | `mise exec -- pnpm install` |
| `go.sum` | モジュールのディレクトリで `mise exec -- go mod tidy` |
| `mise.lock` | `make tools-lock` |
| `uv.lock` | `mise exec -- uv lock` |
| `infra/live/providers.lock.hcl` | `make infra-lock` |
| `*.gen.go`、`*.gen.ts`、`*.gen.json`、`docs/adr/README.md` | `make gen` |
| `docs/generated/edges.md` | `make gen` |
| `docs/generated/db/` | `make gen-db-docs`。Docker が要る |

そのあと、それぞれに `git add` を実行する。
変わったロックファイルと生成物は、コマンドが次にすることの中で示す。

## 更新のあとにすること

1. `make setup` を実行する。固定した道具、依存、Git のフックは、更新で変わることがある。
2. `make gen` を実行する。何も変わらないはずである。変わったら、書かれたものも更新と一緒にコミットする。
3. `make check` を実行し、示されたものを直す。
4. `docs/adr/template/` で変わった記録を読む。自分の記録がその記録を置き換えているなら（TPL-0001）、自分の記録がまだ成り立つかを確かめる。
5. 更新を `chore: take the template at <version>` という1つのコミットにし、プルリクエストを開く。遅いチェックは、そこで CI が実行する。

## 取り消す

コミットの前なら、`git reset --hard` でリポジトリは `HEAD` に戻る。更新を始めたとき、作業ツリーに変更はなかったからである。
コミットのあとなら、`git revert` でコミットを打ち消す。プッシュの前なら、`git reset --hard HEAD~1` でコミットを捨ててもよい。

## 以前のプロジェクトの最初の更新

v0.2.0 までの init は、`.template-origin.toml` に引数を記録していない。
`make init` に渡したとおりの引数を、1度だけ渡す。更新は、その引数を記録に書く。

```sh
make template-update VERSION=<tag> MODULE=github.com/<owner>/<repository> NAME=<project>
```

`NAME` を省くと、`make init` と同じく `MODULE` の最後の要素になる。見本を残したなら、`KEEP_SAMPLES=1` を渡す。

そうしたバージョンのプロジェクトには、ターゲット `template-update` もない。
取り込むバージョンのスクリプトを、1度だけ動かす。ターゲットは、その更新で入る。

```sh
curl -fsSL https://raw.githubusercontent.com/ma-chisuke/go-nextjs-ddd-monorepo/<tag>/tools/scripts/template-update.sh -o /tmp/template-update.sh
bash /tmp/template-update.sh --module github.com/<owner>/<repository> --name <project> <tag>
```

スクリプトは、ターゲットと同じ引数を取る。`--dry-run`、`--template`、`--from`、`--module`、`--name`、`--keep-samples true|false` である。
init がこの記録より古く、`.template-origin.toml` がないリポジトリは、先にこのファイルを手で書いてコミットする。
中身は、`make init` を動かしたコミットについて、次のコマンドが出力する行である。

```sh
git show --no-patch --format='url = "https://github.com/ma-chisuke/go-nextjs-ddd-monorepo"%ncommit = "%H"%ntree = "%T"%ndate = "%cs"' <commit>
```

## 出発点にできないもの

更新は、プロジェクトが今いるバージョンの init を動かす。

- init がもうビルドできないか動かないバージョンは、出発点にできない。固定した Go がもうダウンロードできない場合や、その init が引数で失敗する場合である。コマンドは止まり、どちらかを示す。
- コマンドが見つけられないバージョンも、出発点にできない。記録が示すコミットをテンプレートが持たず、記録の `tree` を持つコミットもない場合である。`make init` の前にファイルが変わると、こうなる。そのときは、`FROM=<tag or commit>` でバージョンを示す。

出発点が動かないなら、動く後のバージョンを `FROM` で示す。
その場合、本当の出発点からそのバージョンまでのテンプレートの変更は、プロジェクトの変更に見える。更新はそれを保つか、そこに衝突を残し、そのファイルを新しくはしない。
そうしたファイルは、手でテンプレートと比べる。

## どのパスが誰のものか

この表は取り決めであり、それを守らせるチェックはない（TPL-0029）。
テンプレートのファイルを多く変えたプロジェクトでは、衝突が多くなる。

| 持ち主 | パス | 更新がすること |
|---|---|---|
| テンプレート | `tools/`、`make/`、`.claude/hooks/`、`.github/`、`infra/modules/`、`backend/internal/platform/`、`docs/adr/template/` の記録 | テンプレートの変更を取り込む。プロジェクトがこれらを変えるのは、理由を書き残したときに限る。変えざるをえなかったことは、フィードバックとして送る（TPL-0027）。 |
| プロジェクト | `backend/`、`frontend/`、`contracts/`、`docs/contexts/` にある区切られた文脈、プロジェクト自身の決定記録、`infra/live/*/env.hcl` | テンプレートが同じ名前のファイルを足さない限り、触らない。 |
| 両方 | `Makefile`、`mise.toml`、`package.json`、`AGENTS.md`、`README.md`。`docs/guides/` のガイド、`.claude/skills/` のスキル、`infra/live/_units/` のユニットもそうである | 両方の変更をマージする。ここでは、更新が衝突で終わることがある。 |

`.template-origin.toml` は更新のものである。

| 行 | 意味 | 書くもの |
|---|---|---|
| `url` | テンプレートのリポジトリ。更新はここから取得する | `make init` と、それぞれの更新 |
| `version` | `commit` の時点での最後のリリース。テンプレートにリリースがあった場合に書く | `make init` と、それぞれの更新 |
| `commit`、`tree`、`date` | リポジトリが今いるテンプレートのコミットと、そのツリーと日付。GitHub が作ったリポジトリでは、最初の更新までは、`commit` はリポジトリの最初のコミットである | `make init` と、それぞれの更新 |
| `[init]` | `make init` の引数。`module`、`name`、`keep-samples` | `make init` と、引数を渡された更新 |
| `[starter]` の `commit` | スターターファイルが示すコミット。見本を持つ | 見本を取り除いた `make init`。それぞれの更新はこれを保つ |

テンプレートへのフィードバックには、表 `[init]` より前の行を書き、`[init]` と `[starter]` は書かない。この2つの表は、プロジェクトの名前を含むからである。

<!-- i18n-source: template-update.md sha256:fa24475db443be22ddaf9e3aaef32acc0ea6b5026c2f087a6ce9856b1f43b15d -->
