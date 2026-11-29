# ADR-0012: The tool conventions come from nlink-jp/mcptool

| Field | Value |
|-------|-------|
| Status | **Accepted** (2026-11-29) |
| Date | 2026-11-29 |
| Binds | video-studio-mcp |
| Decision makers | nlink-jp maintainers |
| Triggered by | Organization ADR-031 (the MCP tool conventions live in one module, and servers stop copying them); issue nlink-jp/video-studio-mcp#3 |

> The Japanese text (`docs/ja/adr/0012-tool-conventions-through-mcptool.ja.md`) is the source; this is its translation.

## Context

ADR-0011 moved the protocol layer onto nlink-jp/mcp. The conventions above it stayed as copied from voice-studio-mcp and data-toolbox-mcp:

- `internal/mcpserver` (`New`, `RegisterTool`, `Tool`, `RawResult`, `RequestMeta`, `Call`, the mapping of results and errors)
- `internal/transport` (the holder of the streams)
- `internal/workdir` (`NewResolver(serverDirs…)`: the layer that carries pathguard's judgement and `_meta` onto `toolerr` errors)
- `unmarshalStrict` (encoding/json decoding)
- `internal/toolerr`'s `Error` type (`New`, `Newf`, `WithDetails`, `Is`)
- `internal/job` (the async renders of `master async:true`; ADR-0003)
- the start-up hooks (`notifyContext`, `drainJobs`)

video-studio-mcp is a server with jobs. It has three tools, `get_usage`, `master` and `check_job`; `master` requires work_dir.

## Decision

Follow mcptool's migration policy (`docs/en/migration.md`, up to v0.1.6). The items that apply here:

1. **Registering the tools (policy §2.1)**:
   - `tools.Register(ms, d)` registers `get_usage` with `mcptool.AddNoArgs` and `master` and `check_job` with `mcptool.Add`, and returns an error.
   - The handlers become named functions (`(*Deps).master`, `(*Deps).checkJob`), which the tests call directly with a decoded struct.
   - The schemas stay as they are; only `check_job`'s description gains the `cancelled` state.
   - `internal/mcpserver` and `internal/transport` go.
2. **The error type (policy §1)**: `internal/toolerr` becomes the code constants only. `CodeInvalidArguments` and `CodeMissingArgument` name mcptool's constants. The two the job manager now answers with (`too_many_jobs`, `shutting_down`) are added.
3. **Handlers and errors (policy §2.2)**:

   | Case | Now | From here | details |
   |---|---|---|---|
   | `workspace_id`, `manifest_path` or `job_id` left out (or `null`) | `missing_argument` ("… is required") | mcptool's `missing_argument` (`missing required argument "…"`) | `argument: <name>` |
   | One of them empty | `missing_argument` | `invalid_arguments` (message unchanged) | `argument: <name>` |
   | One of them whitespace only | passed (and became another error: `invalid_workspace_id`, an unreadable manifest) | `invalid_arguments` (as empty) | `argument: <name>` |
   | A render override (`width`, `height`, `fps`, `fade_seconds`) out of range | `invalid_arguments` (only the message said which) | `invalid_arguments` (message unchanged); the overrides are applied and checked one at a time, and the one that broke it is named | `argument: <name>` |
   | An `output_name` with a path | `invalid_arguments` | `invalid_arguments` (message unchanged) | `argument: "output_name"` |
   | An unknown name, a name in another case, a wrong type | `invalid_arguments` (encoding/json's wording; a name in another case passed) | `invalid_arguments` (mcptool's `unknown argument "…"`, `argument "…" must be …`) | `argument: <name>` |

4. **work_dir (policy §2.4)**:
   - The resolver is built in `cmd`'s `workDirResolver` as `mcptool/workdir.New(pgwd.Options{Protected: …, RequiredHint: …})`. The protected place is, as now, `pathguard.ServerDir(configDir(), "")`.
   - `RequiredHint` keeps today's sentence. Not one character of `work_dir_required`'s message changes.
   - `workspace` judges a file by the sentence of `LocalPath`'s answer alone. `LocalPath` returns `(reason, why)`, so the caller takes `why` (policy §2.4).
   - `internal/workdir` goes.
5. **Jobs (policy §2.5)**:
   - `internal/job` becomes `job.New[Progress](job.Options{Unbounded: true})`. A render starts at once, with no queue, as now. Live jobs are held to mcptool's default of 128 (there was no limit).
   - The work is passed as a `Work[P]` function; `master.Build` returns an error when it sees the cancellation.
   - `check_job`'s answer is built from `Snapshot[Progress]` (`statusOf`). Its fields (`job_id`, `state`, `progress{phase, done, total}`, `result`, `error`, `started_at`, `finished_at`) stay as they are; on `done`, `progress` is set to `done = total`, `phase = "done"`, as now.
   - The states are spelled as mcptool spells them (`running`, `done`, `failed`, `cancelled`). A cancellation was recorded as `failed` (`render_failed`); it is `cancelled`, with `error` carrying `render_failed` and a message saying the server's shutdown cancelled it.
   - A render that is not accepted is answered `too_many_jobs` or `shutting_down`.
   - The "not found" message stays (`job_not_found`, "re-run master").
   - The job ids are mcptool's (`job_` and 16 hex digits), the same shape as now.
6. **Serving (policy §2.3)**:
   - `runServe` builds the server in `newServer` with `mcptool.New`, registers with `tools.Register` and runs it with `serve.Run`. The log is `internal/logging`'s slog, passed in `mcptool.Options{Logger}` and `serve.Options{Logger}`.
   - The async renders are `serve.Options.Background`, with `DrainTimeout` kept at `jobDrain` (30 s): at the server's end (end of input, SIGINT, SIGTERM) mcptool stops them and waits for each to stop its ffmpeg and sweep its private directory. `serveOptions(deps, logger)` builds these options in one place.
   - mcptool's defaults (`Workers` 1, `QueueDepth` 256) are ADR-0011's values. The instructions are sent as before.
   - `Deps.JobCtx` goes: the renders run under the job manager's own ctx.
7. **Tests (policy §5)**:
   - The test harness calls `(*Deps).master` and `(*Deps).checkJob` directly, with a struct decoded so that only declared names, spelt exactly, are taken (`callTool`). The tool list comes from the real `tools/list`.
   - `tooltest.ProbeMatrix` and `tooltest.SchemaContract` (`master` is a tool that returns paths) run against the real tool table.
   - All three tools refuse an unknown name and a name in another case, by name.
   - 11 refusals are compared whole (code, message, details), through the served tools.
   - A call naming work_dir only in `_meta` renders; with neither, `work_dir_required` carries this server's sentence.
   - `check_job`'s answer is compared whole state by state (running, done, failed, cancelled while running, cancelled before starting), and so are the `too_many_jobs` and `shutting_down` messages.
   - Renders start side by side without waiting, and the 129th is refused.
   - `serve.Options`' Background and drain bound (30 s), that `serve` sets no `Workers` or `QueueDepth` (AST), and that mcptool's warnings reach the repository's log are checked.
   - The manual's error table names every `toolerr` code (read from the source) and `internal_error`.
   - Before and after are compared with `mcpsnap` v0.1.6 (before: v0.8.0; after: the `dist/` binary; both with HOME cut off). A synchronous and an async render were run with real ffmpeg, as a client would.
8. **Dependency**: add `github.com/nlink-jp/mcptool` v0.1.6 (the floor for a server that takes work_dir is v0.1.5). `github.com/nlink-jp/mcp` becomes v0.4.0.
9. **Version**: a minor bump (v0.9.0).

## What changes outside (from mcptool's detailed design §5.1)

- Argument errors carry `details.argument`. A required argument left out is `missing_argument`; an empty or whitespace-only one is `invalid_arguments` (the table in 3).
- A name in another case is refused.
- A cancelled async render is in state `cancelled` (it was `failed`). At most 128 renders are live; beyond that a render is refused with `too_many_jobs`, and during the server's shutdown with `shutting_down`.
- `get_usage` answers, as before, with one plain-text block.
- `<`, `>` and `&` arrive unescaped: as they are, not as `\u003c`, `\u003e`, `\u0026`. The values are the same. This touches results (paths, page titles, ffmpeg's stderr tail) and error texts.
- A result that cannot be encoded is an `internal_error` result instead of a JSON-RPC error; an error with no code is `internal_error` JSON instead of plain text.
- With several problems in one call, the first one reported may change (unknown → missing → type); a required argument left out is reported before a missing work directory.
- The manual's error table gains `invalid_arguments`, `missing_argument`, `too_many_jobs`, `shutting_down`, `render_failed`, `internal_error` and `workspace_failed` rows.

The differences `mcpsnap` showed are the argument errors' `details.argument`, `check_job`'s description and `master`'s `width`/`height` descriptions (now naming the 16–8192 bound), and nothing else.

These changes are one commit: all of them follow from replacing the shell with mcptool and none can be had apart from the others.

## Defects found (closed by the migration)

- Arguments were decoded with encoding/json, so a name in another case was taken as the declared one. mcptool tells them apart and refuses it.
- A cancelled async render was recorded as `failed`. It is `cancelled` (policy §4).
- There was no limit on live jobs. It is 128 (policy §4).
- A whitespace-only `workspace_id`, `manifest_path` or `job_id` passed the empty check. It is refused as empty.
- An error in a render override did not name the argument. It does.
- `workspace_failed` was returned but missing from the manual's error table. The row is added, and the table's test reads every code from `toolerr`'s source.
- An error with no code came back as plain text, and a result that could not be encoded as a JSON-RPC error. Both are `internal_error`.

Found by the independent verification of this migration (fixed in the same release):

- `Unbounded`'s `Submit` records the job `queued` and starts it in another goroutine, so a `check_job` right after the submission could answer an undocumented `queued` (it was `running` from the submission). `statusOf` answers `queued` as `running`.
- A workspace file that could not be opened or written came back with no code (`internal_error` from a synchronous render, `render_failed` from an async one). It is `workspace_failed`; a missing file is `workspace_failed` too and still `fs.ErrNotExist` for `errors.Is` (present before the migration).
- The canvas had no upper bound: `width: 40000, height: 40000` with a caption allocated about 6.4 GB inside the server for the caption canvas alone. It is bounded at 8192 a side, the page images' own bound (present before the migration). An 8192x8192 caption canvas is still about 256 MiB, so 128 such renders at once could reach about 32 GiB; the renders are the operator's own agent's, which gains nothing it could not do with its own ffmpeg, and this is accepted.
- The job manager was given no logger, so a render's panic stack went to stderr, not the configured log file. `NewJobs(logger)` passes it.
- Note: `cancelled` and `shutting_down` happen only at the server's end, after stdin closed; on this stdio server no call can read them. They are fixed so the record is right; no client sees that answer.

## Consequences

- `internal/tools` keeps only the tools, their checks and the assembly of `check_job`'s answer; `internal/toolerr` only the code constants.
- A defect in the conventions or the job manager is fixed once in mcptool and arrives when the floor is raised.

## Alternatives considered

| Option | Why not |
|---|---|
| Keep `internal/job` | It keeps a copy, and with it the cancellation and limit defects |
| Queue the renders (`Runners`) | It changes today's behaviour (a render starts at once); the renders are ffmpeg processes and there is no reason to queue them |
| Give `check_job` mcptool's `Snapshot` fields (`queued_at` and the like) | It changes the shape a client sees; policy §2.5 keeps the fields as they are |

## References

- Organization ADR-031 (the conventions layer in one module)
- nlink-jp/mcptool v0.1.6: `docs/en/migration.md`, `docs/en/design.md` §5
- ADR-0003 (async rendering), ADR-0011 (protocol layer)
