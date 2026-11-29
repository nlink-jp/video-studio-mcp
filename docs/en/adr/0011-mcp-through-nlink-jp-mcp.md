# ADR-0011: The MCP protocol layer becomes nlink-jp/mcp — both eras

| Field | Value |
|-------|-------|
| Status | **Accepted** (2026-11-28) |
| Date | 2026-11-28 |
| Binds | video-studio-mcp |
| Decision makers | nlink-jp maintainers |
| Triggered by | Organization ADR-030 (every MCP implementation speaks both eras and takes its protocol layer only from nlink-jp/mcp); issue nlink-jp/video-studio-mcp#2 |

## Context

`internal/mcpserver`, `internal/transport` and `internal/jsonrpc` were a hand-written stdio MCP server, ported from
voice-studio-mcp / data-toolbox-mcp, fixed at 2024-11-05 and speaking the legacy era only (the `initialize`
handshake), so a modern-only client of the 2026-07-28 revision could not reach it. video-studio-mcp belongs to family
C (mcpserver; nlink-jp/mcp's server-migration §1), whose reference implementation is data-toolbox-mcp (its ADR-0013).
The re-measurement of the real peers (2026-11-27, ADR-030 §7) is recorded in asn-lookup's ADR-0001: Claude Code
2.1.311, gem-agent and lagent are all dual-era.

## Decision

Follow the common policy (nlink-jp/mcp's `docs/en/server-migration.md`, v0.3.0), with these items for this
repository:

1. **The shape seen from outside stays (policy §2).** *(Replaced by ADR-0012, 2026-11-29: `internal/mcpserver` and `internal/transport` are gone; the tools register on nlink-jp/mcptool.)* `mcpserver.New(name, version, transport, logger)`,
   `RegisterTool`, `Tools`, `Call`, `SetInstructions`, `RequestMeta`, `WithRequestMeta`, `RawResult` and
   `ContentBlock` stay; nothing is added. `Serve(ctx)` calls `AddTool` in registration order, then
   `ToolServer.Serve`. A handler's value becomes the same content as before (a `RawResult` verbatim, any other value
   one JSON text block, a `*toolerr.Error` its JSON as an isError, any other error its text as an isError);
   `req.Meta` goes into the ctx. `Call` stays the in-process path the tool tests use.
2. **Transport (policy §2)**: `transport.NewStdioTransport(in, out)` stays as the holder of the two streams (`In`,
   `Out`); its 1 MiB `bufio.Scanner` and read/write code go. `internal/jsonrpc` goes.
3. **Options (policy §2)**: `Workers` 1 (calls were served one at a time), `QueueDepth` 256; the logger is the one
   `internal/logging` builds (without one, `New` logs Warn and above to stderr).
4. **Behaviour that changes (policy §4)**:
   - An unknown tool is -32602 instead of -32601; `ping` gets `{}` instead of -32601.
   - `tools/*` before initialize is -32602, and so are `arguments` that is not an object.
   - A request with `"id":null` gets -32600 (it was silent, as a notification).
   - The line cap goes from 1 MiB to 16 MiB; a line over it gets -32600 and reading goes on (it stopped). A blank line
     is no longer answered (it got -32700).
   - A failed write to stdout stops the server (it was logged and reading went on).
   - A panic in a tool is answered -32603 and the server goes on (it ended the process).
   - The version moves from a fixed 2024-11-05 to legacy negotiation and the modern era.
   - SIGINT and SIGTERM (`signal.NotifyContext`) cancel the server's ctx, even mid-read: the running call is
     cancelled and `Serve` returns within the module's shutdown grace (5 s); it returns nil, so the caller's
     `context.Canceled` check goes.
5. **Cancellation (policy §5)**: `notifications/cancelled` cancels a synchronous `master`'s ctx, which kills the
   running ffmpeg (a local process, so killing it stops it); the module sends no answer for the cancelled call. An
   `async: true` render runs under `Deps.JobCtx`, the server's lifetime, so cancelling the call that submitted it does
   not stop it; once `Serve` returns (a signal, or EOF, after which no client can collect a result) the renders are
   cancelled and drained.
6. **Dependency**: `github.com/nlink-jp/mcp` is added.
7. **Version**: minor (v0.8.0).

## Defects found (fixed in their own fix commit)

- **A cancelled render would still have placed its master.** Once the module cancels calls, a `master` cancelled
  while its last ffmpeg finished went on to place `output/<name>.mp4`, and with `keep_intermediates` copied its
  intermediates into `output/tmp`. The ctx is now checked before the master is placed, and intermediates are not kept
  for a cancelled render (server-migration §5), with a test that fails without the fix.
- **A cancelled ffmpeg or ffprobe was reported as one that did not start.** A killed process exits -1, which
  `runFFmpeg` and `probeDuration` read as "did not start"; a cancellation is now reported as itself, and tests cancel
  while probing and mid-segment as well as at the end.
- **Async renders were not waited for on the way out.** At a signal or EOF the process exited while a render was
  still unwinding, its ffmpeg killed by nothing that waited. Once `Serve` returns, the renders are now cancelled and
  serve waits up to 30 s for them (`drainJobs`, `job.Manager.Wait`), with tests.
- **AGENTS.md left nlink-jp/pathguard out of the dependencies.** It is listed now, with nlink-jp/mcp.

## Consequences

- Modern-only clients reach it too; legacy clients are answered as before.
- Tests run through the module's `client` (`internal/mcpserver`, `cmd`); a test against the three probe clients and
  a signal test were added. The tool tests keep calling handlers in-process through `Call`.

## Alternatives considered

| Alternative | Why not |
|---|---|
| Drop `mcpserver` and register the tools on the module directly | Every tool's and test's registration would change; the thin layer leaves the tools unchanged |

## References

- Organization ADR-030, ADR-025
- nlink-jp/mcp v0.3.0: `docs/en/server-migration.md`
- data-toolbox-mcp ADR-0013 (family C's reference implementation)
- asn-lookup ADR-0001 (the re-measured peers)
- Issue nlink-jp/video-studio-mcp#2
