# ADR-0011: MCP のプロトコル層を nlink-jp/mcp にする — 新旧両方の時代を話す

| 項目 | 値 |
|-------|-----|
| Status | **Accepted**（2026-11-28） |
| Date | 2026-11-28 |
| Binds | video-studio-mcp |
| Decision makers | nlink-jp maintainers |
| Triggered by | 組織 ADR-030（MCP の実装は新旧両方の時代を話し、プロトコル層は nlink-jp/mcp だけから取る）。issue nlink-jp/video-studio-mcp#2 |

## Context

`internal/mcpserver`・`internal/transport`・`internal/jsonrpc` は、voice-studio-mcp・data-toolbox-mcp から移植した
手書きの stdio MCP サーバだった。版は固定の 2024-11-05 で、旧方式（`initialize` の握手）だけを話す。そのため、
2026-07-28 版の新方式専用のクライアントからはつながらない。video-studio-mcp は家系 C（mcpserver。nlink-jp/mcp の
文書 server-migration §1）に属し、その参照実装は data-toolbox-mcp（同リポの ADR-0013）である。実際の相手の測り直し
（2026-11-27、ADR-030 §7）は asn-lookup の ADR-0001 にある。Claude Code 2.1.311・gem-agent・lagent は、どれも
両対応だった。

## Decision

共通の方針（nlink-jp/mcp の `docs/ja/server-migration.ja.md`、v0.3.0）に従う。このリポに当てはまる項目は次のとおり。

1. **外から見える形は変えない（方針 §2）。** *（ADR-0012 で置き換えた、2026-11-29: `internal/mcpserver`・`internal/transport` は消え、ツールは nlink-jp/mcptool に登録する。）* `mcpserver.New(name, version, transport, logger)`・`RegisterTool`・
   `Tools`・`Call`・`SetInstructions`・`RequestMeta`・`WithRequestMeta`・`RawResult`・`ContentBlock` を残し、足す
   ものは無い。`Serve(ctx)` は、登録順に `AddTool` してから `ToolServer.Serve` を呼ぶ。ハンドラの値は、これまでと
   同じ形の結果に写す（`RawResult` はそのまま、それ以外の値は JSON の text block 1 つ、`*toolerr.Error` はその JSON
   の isError、ほかの error は文の isError）。`req.Meta` は ctx に載せる。`Call` は、ツールの試験が使うプロセス内の
   道として残す。
2. **transport（方針 §2）**: `transport.NewStdioTransport(in, out)` は、入出力の入れ物として残す（`In`・`Out`）。
   1 MiB の `bufio.Scanner` と、読み書きの処理は消す。`internal/jsonrpc` は消す。
3. **選択肢（方針 §2）**: `Workers` は 1（呼び出しは 1 つずつ処理していた）、`QueueDepth` は 256。ログは、リポの
   `internal/logging` が作る slog をそのまま渡す。ロガーがなければ、`New` は Warn 以上を stderr に出す。
4. **変わる振る舞い（方針 §4）**:
   - 未知のツールは -32601 から -32602 になる。`ping` には -32601 ではなく `{}` を返す。
   - initialize の前の `tools/*` は -32602 になる。オブジェクトでない `arguments` も -32602 になる。
   - `"id":null` の要求は -32600 になる（これまでは通知として黙っていた）。
   - 1 行の上限は 1 MiB から 16 MiB になる。上限を超えた行は -32600 を返して読み続ける（これまでは止まった）。
     空行には答えなくなる（これまでは -32700）。
   - stdout への書き込みの失敗で止まる（これまではログに出して読み続けた）。
   - ツールの panic には -32603 を返し、サーバは動き続ける（これまではプロセスが終わった）。
   - 版は 2024-11-05 固定から、旧方式の交渉と新方式に変わる。
   - SIGINT・SIGTERM（`signal.NotifyContext`）で、読み取りの途中でもサーバの ctx が取り消される。動いている呼び出しは
     取り消され、`Serve` はモジュールのシャットダウンの猶予（5 秒）のうちに戻る。`Serve` は nil を返すので、呼び出し側の
     `context.Canceled` の見分けを消す。
5. **取り消し（方針 §5）**: `notifications/cancelled` で同期の `master` の ctx が取り消され、動いている ffmpeg を殺す
   （手元のプロセスなので、殺せば止まる）。モジュールは、取り消された呼び出しには答えない。`async: true` の描画は
   サーバの寿命である `Deps.JobCtx` で動くので、それを出した呼び出しを取り消しても止まらない。`Serve` が戻ったら（信号でも、
   もうどのクライアントも結果を受け取れない EOF でも）、描画を取り消して待つ。
6. **依存**: `github.com/nlink-jp/mcp` を足す。
7. **版**: minor を上げる（v0.8.0）。

## 見つけた不具合（別の fix コミットで直した）

- **取り消された描画が、完成品を置いてしまうところだった。** モジュールが呼び出しを取り消すようになると、最後の ffmpeg が
  終わるところで取り消された `master` は、そのまま `output/<名前>.mp4` を置き、`keep_intermediates` なら中間ファイルを
  `output/tmp` に写していた。完成品を置く前に ctx を確かめ、取り消された描画では中間ファイルを残さないようにした
  （server-migration §5）。直す前に落ちる試験つき。
- **取り消された ffmpeg や ffprobe を、始まらなかったものとして報告していた。** 殺されたプロセスは -1 で終わり、
  `runFFmpeg` と `probeDuration` はそれを「did not start」と読んでいた。取り消しは取り消しとして報告するようにした。
  試験は、最後だけでなく、音声を調べている途中と段の途中でも取り消す。
- **終わるときに、非同期の描画を待っていなかった。** 信号や EOF で、描画が片づく前にプロセスが終わっていた。`Serve` が
  戻ったら描画を取り消し、最大 30 秒待つようにした（`drainJobs`・`job.Manager.Wait`。試験つき）。
- **AGENTS.md の依存の一覧に nlink-jp/pathguard が抜けていた。** nlink-jp/mcp とともに挙げた。

## Consequences

- 新方式専用のクライアントからもつながる。旧方式のクライアントには、これまでどおり答える。
- 試験はモジュールの `client` で動かす（`internal/mcpserver`・`cmd`）。探りのクライアント 3 種の組み合わせと、信号の
  試験を足した。ツールの試験は、これまでどおり `Call` でハンドラをプロセス内で呼ぶ。

## Alternatives considered

| 案 | 採らない理由 |
|---|---|
| `mcpserver` を消し、ツールを直接モジュールに登録する | ツールと試験の登録の形がすべて変わる。薄い層を残せば、ツールは変わらない |

## References

- 組織 ADR-030、ADR-025
- nlink-jp/mcp v0.3.0: `docs/ja/server-migration.ja.md`
- data-toolbox-mcp ADR-0013（家系 C の参照実装）
- asn-lookup ADR-0001（実際の相手の測り直し）
- issue nlink-jp/video-studio-mcp#2
