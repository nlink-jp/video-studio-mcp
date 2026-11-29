# ADR-0012: ツールの作法を nlink-jp/mcptool にする

| 項目 | 値 |
|-------|-----|
| Status | **Accepted**（2026-11-29） |
| Date | 2026-11-29 |
| Binds | video-studio-mcp |
| Decision makers | nlink-jp maintainers |
| Triggered by | 組織 ADR-031（MCP のツールの作法を 1 つのモジュールに置き、サーバは写すのをやめる）。issue nlink-jp/video-studio-mcp#3 |

## Context

ADR-0011 で、プロトコル層は nlink-jp/mcp に移った。その上の作法は、voice-studio-mcp・data-toolbox-mcp から写したまま残っていた。

- `internal/mcpserver`（`New`・`RegisterTool`・`Tool`・`RawResult`・`RequestMeta`・`Call`、結果と誤りの写し）
- `internal/transport`（入出力の入れ物）
- `internal/workdir`（`NewResolver(serverDirs…)`。pathguard の判定と `_meta` を `toolerr` の誤りに写す層）
- `unmarshalStrict`（encoding/json の読み取り）
- `internal/toolerr` の `Error` 型（`New`・`Newf`・`WithDetails`・`Is`）
- `internal/job`（`master async:true` の非同期の描画。ADR-0003）
- 起動のつなぎ（`notifyContext`・`drainJobs`）

video-studio-mcp は、ジョブを持つ家系である。ツールは `get_usage`・`master`・`check_job` の 3 本で、`master` は work_dir を必須に取る。

## Decision

mcptool の移行の方針（`docs/ja/migration.ja.md`、v0.1.6 まで）に従う。このリポに当たる項目は次のとおり。

1. **ツールの登録（方針 §2.1）**:
   - `tools.Register(ms, d)` は、`get_usage` を `mcptool.AddNoArgs`、`master`・`check_job` を `mcptool.Add` で登録し、誤りを返す。
   - ハンドラは名前のある関数にする（`(*Deps).master`・`(*Deps).checkJob`）。試験はそれを、読み取り済みの構造体で直に呼ぶ。
   - スキーマはいまのまま。`check_job` の記述だけ、状態に `cancelled` を足す。
   - `internal/mcpserver`・`internal/transport` は消す。
2. **誤りの型（方針 §1）**: `internal/toolerr` はコードの定数だけにする。`CodeInvalidArguments`・`CodeMissingArgument` は mcptool の定数を指す。ジョブの管理が新しく返す 2 つ（`too_many_jobs`・`shutting_down`）を足す。
3. **ハンドラと誤り（方針 §2.2）**:

   | 場面 | いま | これから | details |
   |---|---|---|---|
   | `workspace_id`・`manifest_path`・`job_id` を省いた（`null` も） | `missing_argument`（「… is required」） | mcptool の `missing_argument`（`missing required argument "…"`） | `argument: <名前>` |
   | それらが空 | `missing_argument` | `invalid_arguments`（文はいまのまま） | `argument: <名前>` |
   | それらが空白だけ | 通っていた（`invalid_workspace_id`・読めない manifest など、別の誤りになった） | `invalid_arguments`（空と同じ） | `argument: <名前>` |
   | 描画の上書き（`width`・`height`・`fps`・`fade_seconds`）が範囲外 | `invalid_arguments`（どれが崩したかは文だけ） | `invalid_arguments`（文はいまのまま）。上書きを 1 つずつ当てて検め、崩したものの名前を挙げる | `argument: <名前>` |
   | `output_name` がパスを含む | `invalid_arguments` | `invalid_arguments`（文はいまのまま） | `argument: "output_name"` |
   | 未知の名前・大文字小文字の違う名前・型の誤り | `invalid_arguments`（encoding/json の文。大文字小文字の違いは通っていた） | `invalid_arguments`（mcptool の `unknown argument "…"`・`argument "…" must be …`） | `argument: <名前>` |

4. **work_dir（方針 §2.4）**:
   - リゾルバは `cmd` の `workDirResolver` で `mcptool/workdir.New(pgwd.Options{Protected: …, RequiredHint: …})` として作る。守る場所は、いまと同じく `pathguard.ServerDir(configDir(), "")`。
   - `RequiredHint` の文はいまのまま。`work_dir_required` の文は一字も変わらない。
   - `workspace` は、`LocalPath` の答えのうち文（`why`）だけで判定する。`LocalPath` は `(reason, why)` を返すので、呼ぶ側で `why` を取り出す（方針 §2.4）。
   - `internal/workdir` は消す。
5. **ジョブ（方針 §2.5）**:
   - `internal/job` を `job.New[Progress](job.Options{Unbounded: true})` に替える。描画は、いまと同じく、待ち行列を持たずにすぐ始まる。生きているジョブは、mcptool の既定の 128 までにする（いままで上限が無かった）。
   - 仕事は `Work[P]` の関数で渡す。`master.Build` は取り消しを見ると error を返す。
   - `check_job` の答えは `Snapshot[Progress]` から組み立てる（`statusOf`）。欄（`job_id`・`state`・`progress{phase, done, total}`・`result`・`error`・`started_at`・`finished_at`）は、いまのまま。`done` では、いまと同じく `progress` を `done = total`・`phase = "done"` にする。
   - 状態の綴りは mcptool にそろえる（`running`・`done`・`failed`・`cancelled`）。取り消しは、いままで `failed`（`render_failed`）と記録していた。`cancelled` にし、`error` には `render_failed` と「サーバの終了で取り消された」旨を書く。
   - 受け付けられなかった描画は `too_many_jobs`・`shutting_down` で答える。
   - 「見つからない」の文は、いまのまま（`job_not_found`、「re-run master」）。
   - ジョブ ID の形は mcptool のもの（`job_` と 16 桁の 16 進）になる。いまと同じ形である。
6. **起動（方針 §2.3）**:
   - `runServe` は `newServer` で `mcptool.New` を作り、`tools.Register` で登録し、`serve.Run` で走らせる。ログは `internal/logging` の slog を `mcptool.Options{Logger}` と `serve.Options{Logger}` に渡す。
   - 非同期の描画は、`serve.Options.Background` に渡し、`DrainTimeout` は `jobDrain`（30 秒）のまま。サーバの終わり（入力の終わり・SIGINT・SIGTERM）で mcptool が止め、ffmpeg を止めて私有のディレクトリを片づけるのを待つ。`serveOptions(deps, logger)` が、この選択肢を 1 か所で作る。
   - mcptool の既定（`Workers` 1・`QueueDepth` 256）は、ADR-0011 の値と同じである。instructions はいまのまま送る。
   - `Deps.JobCtx` は消す。描画は、ジョブの管理が持つ ctx の下で走る。
7. **試験（方針 §5）**:
   - 試験の道具は、`(*Deps).master` と `(*Deps).checkJob` を、宣言した名前だけを受ける形で読み取った構造体で直に呼ぶ（`callTool`）。ツールの一覧は本物の `tools/list` から取る。
   - 本物のツールの表に対して、`tooltest.ProbeMatrix` と `tooltest.SchemaContract`（`master` は path を返すツール）を当てる。
   - 3 本のツールで、未知の名前と大文字小文字の違う名前を、名前を挙げて断ることを確かめる。
   - 断り 11 通りを、サーバ越しに答えの全体（コード・文・details）で比べる。
   - `_meta` だけで work_dir を渡すと描けること、どちらも無ければこのサーバの文の `work_dir_required` になることを確かめる。
   - `check_job` の答えを状態ごとに丸ごと比べる（走っている・終わった・失敗・走っている間の取り消し・始まる前の取り消し）。`too_many_jobs`・`shutting_down` の文も比べる。
   - 描画が待たずに並んで始まること、129 本目を断ることを確かめる。
   - `serve.Options` の Background と待ちの上限（30 秒）、`serve` が `Workers`・`QueueDepth` を設定しないこと（AST）、mcptool の警告が repository のログに届くことを確かめる。
   - 説明書の誤りの表が、`toolerr` の全てのコード（ソースから読む）と `internal_error` を挙げることを確かめる。
   - 移行の前後を `mcpsnap` v0.1.6 で比べる。前は v0.8.0、後は `dist/` のバイナリで、どちらも HOME を切り離して走らせた。本物の ffmpeg で、同期・非同期の描画を、利用者の側から通した。
8. **依存**: `github.com/nlink-jp/mcptool` v0.1.6 を足す（work_dir を取るサーバの下限は v0.1.5）。`github.com/nlink-jp/mcp` は v0.4.0 になる。
9. **版**: minor を上げる（v0.9.0）。

## 外から見える変化（mcptool の詳細設計 §5.1 から）

- 引数の誤りに `details.argument` が入る。必須の欠けは `missing_argument`、空・空白だけは `invalid_arguments` になる（3 の表）。
- 大文字小文字の違う名前を断る。
- 非同期の描画の取り消しは、状態 `cancelled` になる（`failed` だった）。生きている描画は 128 までで、それを超えると `too_many_jobs`、サーバの終わりの途中では `shutting_down` で断る。
- `get_usage` の答えは、いままでどおり平文の 1 ブロックである。
- `<`・`>`・`&` は逃がさずに届く（`\u003c`・`\u003e`・`\u0026` ではなく、そのまま）。値は同じ。結果（パス・ページの題・ffmpeg の stderr の末尾）と誤りの文に当たる。
- 書き出せない結果は、JSON-RPC の誤りではなく `internal_error` の結果になる。コードを持たない誤りは、平文ではなく `internal_error` の JSON になる。
- 1 つの呼び出しに誤りが重なると、最初に報告するものが変わることがある（未知 → 欠け → 型）。必須の引数の欠けは、作業ディレクトリが無いことより先に報告する。
- 説明書の誤りの表に `invalid_arguments`・`missing_argument`・`too_many_jobs`・`shutting_down`・`render_failed`・`internal_error`・`workspace_failed` の行を足す。

`mcpsnap` で見えた差は、引数の誤りの `details.argument`、`check_job` の記述、`master` の `width`・`height` の記述（16〜8192 の上限を書いた）だけである。

これらは 1 つのコミットにする。どれも殻を mcptool に替えたことから出るもので、切り離せない。

## 見つけた不具合（移行で閉じる）

- 引数の読み取りが encoding/json だったので、大文字小文字の違う名前を宣言した名前として受け入れていた。mcptool は区別して断る。
- 非同期の描画の取り消しを `failed` と記録していた。`cancelled` にした（方針 §4）。
- 生きているジョブの数に上限が無かった。128 にした（方針 §4）。
- 空白だけの `workspace_id`・`manifest_path`・`job_id` が空の検査を通っていた。空と同じく断る。
- 描画の上書きの誤りが、どの引数かを挙げていなかった。挙げる。
- `workspace_failed` を返すのに、説明書の誤りの表に無かった。行を足し、表の試験を `toolerr` のソースから全部のコードを読む形にした。
- コードを持たない誤りが平文で、書き出せない結果が JSON-RPC の誤りで返っていた。`internal_error` にした。

この移行の独立検証で見つかったもの（同じ版で直す）:

- `Unbounded` の `Submit` は、ジョブを `queued` と記録してから別の流れで始める。そのため、投げた直後の `check_job` が、説明していない `queued` を返しえた（以前は投げたときから `running`）。`statusOf` で `queued` を `running` と答える。
- ワークスペースのファイルを開けない・書けない誤りが、コードを持たずに返っていた（同期の描画で `internal_error`、非同期で `render_failed`）。`workspace_failed` にする。無いファイルは、`errors.Is(fs.ErrNotExist)` のまま `workspace_failed` も持つ（移行の前からあった）。
- 描画の幅・高さに上限が無く、`width: 40000, height: 40000` に字幕を付けると、字幕の画布だけでサーバの中に約 6.4 GB を確保した。1 辺 8192 までにする（ページの画像と同じ上限。移行の前からあった）。 8192×8192 の字幕の画布でもなお約 256 MiB あり、同時に 128 本描けば約 32 GiB に届きうる。描くのは運用者自身のエージェントで、自分の ffmpeg でできないことを得るわけではないので、この残余は受け入れる。
- ジョブの管理にログを渡しておらず、描画の panic の stack が設定のログファイルではなく stderr に出た。`NewJobs(logger)` で渡す。
- 補足: `cancelled` と `shutting_down` は、サーバの終わり（標準入力が閉じた後）にしか起きない。stdio のこのサーバでは、それを読める呼び出しは無い。記録として正しく残すために直したもので、利用者がその答えを見ることはない。

## Consequences

- `internal/tools` に残るのは、ツール、その検査、`check_job` の答えの組み立てだけになる。`internal/toolerr` には、コードの定数だけが残る。
- 作法とジョブの管理の不具合は mcptool で一度直せば、下限を上げたときに届く。

## Alternatives considered

| 案 | 採らない理由 |
|---|---|
| `internal/job` を残す | 写しを残すことになり、取り消しの記録と上限の不具合もそのまま残る |
| 描画を待ち行列に並べる（`Runners`） | いまの振る舞い（すぐ始まる）を変える。描画は ffmpeg の外のプロセスで、並べる理由は無い |
| `check_job` の欄を mcptool の `Snapshot` の形にする（`queued_at` など） | 利用者に見える形が変わる。方針 §2.5 は欄をいまのままにする |

## References

- 組織 ADR-031（作法の層を 1 つのモジュールに置く）
- nlink-jp/mcptool v0.1.6: `docs/ja/migration.ja.md`・`docs/ja/design.ja.md` §5
- ADR-0003（非同期の描画）・ADR-0011（プロトコル層）
