# Changelog

All notable changes to this project are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/), and the project adheres to
[Semantic Versioning](https://semver.org/).

## [Unreleased]

## [0.9.2] - 2026-12-31

### Fixed

- Release archives no longer contain the absolute paths of the machine that built
  them (`go build -trimpath`), and `make verify-release` refuses an
  archive that does.
- Linux archives record `root:root` as the owner of every file. They named the
  account that built them.
- Built with Go 1.27.5, which `go.mod` now requires (it was 1.27.4). The
  published binaries were built with Go 1.27.4, whose standard library has
  GO-2026-7038.

## [0.9.1] - 2026-11-29

### Fixed

- A missing workspace file read as `workspace_failed` to `errors.As` but not
  to `errors.Is` against a `workspace_failed` error. No caller relied on it;
  the two now agree (found by voice-studio-mcp's verification).

## [0.9.0] - 2026-11-29

### Changed

- **The MCP tools run on the organization's tool-conventions module,
  nlink-jp/mcptool** (ADR-0012, organization ADR-031): arguments are decoded
  before a tool runs, the server is run by mcptool's `serve.Run`, the async
  renders by mcptool's job manager, the work_dir resolver is mcptool's, and
  the error type is mcptool's. What a client sees:
  - **Argument errors name the argument** in `details.argument`.
    `workspace_id`, `manifest_path` or `job_id` left out (or `null`) is
    `missing_argument`, worded `missing required argument "…"`; an empty or
    whitespace-only one is `invalid_arguments` (an empty one was
    `missing_argument`). A render override out of range names the override.
  - An unknown name, a name in another case or a wrong type is worded
    `unknown argument "…"` / `argument "…" must be …`.
  - **A cancelled async render is `cancelled`** (it was `failed`); at most
    128 renders are live (`too_many_jobs` beyond), and a render submitted
    during shutdown is `shutting_down`.
  - `<`, `>` and `&` arrive unescaped in results and error texts. The values
    are the same.
  - With several problems in one call, the first one reported may change
    (unknown → missing → type); a required argument left out is reported
    before a missing work directory.
  - The `work_dir_required` message is unchanged.

### Fixed

- A name in another case was accepted as the declared one. It is refused as
  an unknown argument.
- A cancelled async render was recorded as failed, and there was no limit on
  live renders.
- A whitespace-only `workspace_id`, `manifest_path` or `job_id` passed the
  empty check.
- `workspace_failed` was returned but missing from the manual's error table.
- A workspace file that could not be opened or written (or was missing at
  render time) came back with no code; it is `workspace_failed`.
- The canvas had no upper bound: `width: 40000, height: 40000` with a
  caption allocated about 6.4 GB inside the server. It is at most 8192 a side.
- A `check_job` right after `master async:true` could answer an undocumented
  `queued`; it answers `running`, as before.
- An error with no code came back as plain text, and a result that could
  not be encoded as a JSON-RPC error. Both are `internal_error`.

### Dependencies

- `github.com/nlink-jp/mcptool` v0.1.6 is added; `github.com/nlink-jp/mcp`
  becomes v0.4.0 (mcptool requires it).

## [0.8.0] - 2026-11-28

### Added

- **The MCP server speaks both eras of the protocol** (ADR-0011): the
  2026-07-28 revision, whose clients probe with `server/discover`, as well as
  the earlier `initialize` handshake (2025-11-25, 2025-06-18, 2024-11-05; it was
  fixed at 2024-11-05). The protocol layer is now the organization's shared
  module nlink-jp/mcp (organization ADR-030); the tools, their results and the
  instructions are unchanged.

### Changed

- Protocol details now follow the module:
  - an unknown tool is -32602 (it was -32601); `ping` is answered `{}` (it was
    -32601);
  - `tools/list`, `tools/call` and unknown methods before `initialize` are
    refused with -32602;
  - `arguments` that is not an object is refused with -32602;
  - a request with `"id":null` gets -32600 (it was silent, as a notification);
  - a line may be up to 16 MiB (it was 1 MiB); a longer one gets -32600 and
    reading goes on (it stopped the server); a blank line is skipped (it got
    -32700); a batch gets -32600; a line that is not JSON is answered
    "parse error";
  - a failed write to stdout stops the server (it was logged and reading went
    on);
  - a panic in a tool is answered -32603 and the server goes on (it ended the
    process);
  - up to 256 calls wait behind a running one; more are refused with -32603
    "server busy";
  - `notifications/cancelled` now cancels a synchronous `master`: its ffmpeg is
    killed, no master is placed, and the call is not answered. An
    `async: true` render is not cancelled with the call that submitted it;
  - SIGINT and SIGTERM end the server even while it waits for input: the
    running call is cancelled and the server exits within the module's
    shutdown grace (5 s).

  Requests piped in are still all answered before the server exits at end of
  input.

- `make vuln` — and so `make package` — scans every platform in `PLATFORMS`,
  with the environment `build-all` builds each with. It scanned the host's
  build alone, so an advisory in a Linux- or Windows-only package could not
  stop a release.

### Fixed

- A synchronous `master` cancelled as its last ffmpeg finished would still
  have placed its master and, with `keep_intermediates`, its intermediates;
  a cancelled render now places nothing.
- A cancelled ffmpeg or ffprobe was reported as one that "did not start"; a
  cancellation is reported as itself.
- At a signal or the end of input the server exited while async renders were
  still unwinding; it now cancels them and waits.

## [0.7.1] - 2026-11-14

### Security

- **`golang.org/x/image` is updated from v0.29.0 to v0.46.0.** `govulncheck`
  reported GO-2026-4962 (a crafted font makes the SFNT parser allocate too
  much memory) as reachable, and it is: captions are drawn with a parsed
  font. The only font parsed is the one built into the binary, so nothing a
  manifest supplies reaches that parser. Nine more advisories in the same
  module are in image decoders (TIFF, WebP, BMP) this server does not use.
  The update takes the affected code out of the build.

### Changed

- **Building from source needs Go 1.27.4 or later** (`go.mod`; it was 1.25),
  the release whose standard library carries the fixes published so far. The
  binaries of v0.7.0 were built with Go 1.27.3.
- **`make package` runs the vulnerability check first** (`make vuln`), so a
  release cannot be built past a finding.

## [0.7.0] - 2026-11-04

### Added

- **A bundled skill, `presentation-video`** (#1, ADR-0010). It covers the whole
  chain for one narrated video:
  - settling the destination, which sets the canvas and the kind of captions;
  - page images at the canvas aspect;
  - one voice-studio script and master per page, with line ids unique across
    pages (one workspace shares `wav/<id>.wav`) and a trailing pause;
  - merging the voice credits of every page;
  - the manifest's titles, captions and transitions;
  - `master`, and handing the review to the user.

  mcp-tactics no longer carries this server's guidance (organization ADR-027).
- **The skill ships on every release** as `presentation-video-vX.Y.Z.zip`,
  with the skill folder at the zip's root. `make package` builds it, and
  `make verify-release` refuses a release whose skill zip is missing, stale, or
  built from a dirty tree. `make install-skill` unpacks it into
  `~/.claude/skills/`. The README says how the app, Claude Code, gem-agent and
  lagent install it.
- `make test` runs the organization's skill validator, and
  `internal/tools/skill_test.go` holds the skill to the server:
  - every tool is named;
  - every backticked snake_case identifier or `key:` is a tool, schema
    property, `toolerr` code or json tag (voice-studio's names are listed with
    their owner);
  - retired names stay absent;
  - the manifest example parses.

## [0.6.4] - 2026-11-04

### Changed

- **The config file is read by nlink-jp/toml** (v0.1.1) instead of the
  third-party `BurntSushi/toml`, so the server carries no TOML code from
  outside the organization. The file reads as before: unknown keys are still
  refused, and the removed `[workspace] workspace_dir` is still named with
  what replaced it.

## [0.6.3] - 2026-11-04

### Security

- **Checking that `work_dir` is writable no longer writes anything.** The
  check comes from nlink-jp/pathguard, now v0.3.1 (nlink-jp/pathguard#1). It
  used to create and remove a probe file by name after judging the directory
  by name, so a path component swapped for a link in between could put the
  probe inside a protected place. On macOS and Linux it is now `access(2)`
  (`W_OK|X_OK`), which writes nothing. On Windows writability is no longer
  checked, so `work_dir_not_writable` is never returned there; a directory the
  server cannot write to fails later, at the first write. `get_usage` says so.

### Fixed

- **The Linux archives no longer carry macOS file metadata.** macOS `tar` wrote
  each bundled file's extended attributes (`com.apple.provenance`, and a Dropbox
  attribute where the tree is synced) into the `.tar.gz` twice: as AppleDouble
  `._` members, which GNU tar extracts as stray `._<name>` files beside the real
  ones, and as `LIBARCHIVE.xattr.*` / `SCHILY.xattr.*` pax headers, which it
  reports as unknown keywords. `make package` now archives with
  `COPYFILE_DISABLE=1 tar --no-xattrs`; each setting stops one of the two.
  Archives already published still carry them; the files themselves are
  unaffected.

### Internal

- `make verify-release` also judges each Linux archive: no AppleDouble or other
  macOS metadata members — listed with `--options 'tar:!mac-ext'`, because a
  plain macOS listing folds `._` members away — no extended attributes as pax
  headers, and exactly the canonical binary, `README.md`, `LICENSE` and
  `FONTS_LICENSE`, compared in the C locale.
- The Linux-archive check in `make verify-release` reads each archive's pax
  headers with Python's `tarfile` instead of grepping the decompressed stream,
  which also matched file text that names the keywords (a bundled CHANGELOG,
  for one).

## [0.6.2] - 2026-09-22

### Security

- **Files in the workspace could steer ffmpeg outside it.** A page whose
  contents were an ffconcat list naming an in-workspace link put the outside
  file into the output; and a caller writing into the workspace during a
  render could rewrite the concat list (10 of 10 runs), swap a segment for a
  list, or plant a link where ffmpeg wrote a segment or the master — ffmpeg
  then overwrote the link's target (measured with ffmpeg 9.0.2). Everything
  ffmpeg writes and reads back now lives in a private directory outside the
  workspace — under the user cache directory, which the agent sandboxes'
  write lanes cannot write (their `$TMPDIR` they can) — and only the finished
  MP4 is placed in the workspace through its root (a link at its name is
  replaced, not followed). The page inputs are
  opened with their format pinned: images as single images, audio (and
  ffprobe) from a whitelist of audio formats only, the `file` protocol only.
- A path holding a control character is no longer written into ffmpeg's concat
  list (a newline would add an entry of its own).
- **An image ffmpeg cannot decode no longer runs it without end.** A GIF or a
  truncated PNG named `.png` made ffmpeg fail on every looped frame, with
  stderr growing without bound. Each page image is now decoded before ffmpeg
  runs; one that does not read as PNG or JPEG, or is larger than 8192×8192
  pixels, is refused with `invalid_manifest`.

### Changed

- `keep_intermediates` copies the intermediates into `output/tmp` (on success
  and on every failure); without it nothing is left there, including after a
  failed render. A render's private directory more than a day old (a server
  killed mid-render) is removed by the next render.
- Page audio is accepted in these formats: WAV, MP3, M4A/MP4/MOV, FLAC, Ogg/Opus,
  AAC, WebM/MKA, AIFF, CAF, W64, AU, AC3 and WMA. A file whose contents are a
  playlist or a concat list is refused.
- Page images must be PNG or JPEG, as the README said: other formats ffmpeg
  read by extension (BMP and the like) are now refused. An image's decoder
  comes from its decoded format, so a JPEG named `.png` renders.
- nlink-jp/pathguard v0.3.0.

## [0.6.1] - 2026-09-22

### Security

- **Every file the server reads from a workspace is judged before it is
  read.** A `manifest_path`, or an image or audio the manifest names, that is
  a `.env`, lies in this server's config directory, or is where a link
  directly inside a credential directory points (a workspace can contain
  each) was read: as the manifest its first bytes came back in the parse
  error, as a page it was handed to ffmpeg, and the answer differed from the
  one for a missing file. It is now refused with `path_not_allowed`, the same
  answer whether or not the file is there (ADR-0009, amendment).
- Every page is verified again immediately before ffprobe or ffmpeg opens
  it: a page swapped for a link during a render (minutes, when async) was
  handed over.
- A page whose path holds `%` — its name or the `work_dir` — is refused:
  ffmpeg read `p%d.png` as a sequence and would open `p0.png`, `p1.png`, …
  unjudged.

### Changed

- A page the floor refuses, one that escapes the workspace lexically, and one
  whose path holds `%` are answered on the call, before a job is created and
  before `ffmpeg_not_found`; a refused manifest is `path_not_allowed`, not
  `invalid_manifest`.

## [0.6.0] - 2026-09-22

### Changed

- **Path judgement moved to [nlink-jp/pathguard](https://github.com/nlink-jp/pathguard)**
  (ADR-0009). `internal/workdir` is now an adapter onto it; the resolver is
  built with `workdir.NewResolver(serverOwnedDirs()...)`. Places are compared by
  file identity and by names folded the way the disk folds them, instead of by
  name.
- A `work_dir` is now **refused** in the real places under your home from the
  list gem-agent and lagent use (newly `~/.kube`, `~/.config/gh`, `~/.azure`,
  `~/.terraform.d`, `~/.gemini`, `~/.config/mcp-bridge`, `~/.netrc`, `~/.npmrc`,
  `~/.pypirc`, `~/.git-credentials`, `~/.vault-token`, `~/.docker/config.json`,
  `~/.claude.json`, `~/.bash_history`, `~/.zsh_history`), under every spelling of
  any refused place (another case, a link, a firmlink), wherever a link directly
  inside one of those directories points, in the account's own home too when
  `$HOME` names another, in Linux `/etc`, and whenever the home directory cannot
  be determined. `work_dir_denied` carries `reason` in its `details`.

### Security

- **The workspace directory is judged, not only `work_dir`.** `work_dir=~/.config`
  with `workspace_id=gh` made the workspace `~/.config/gh`, a credential
  directory, and the rendered video and its segments were written into it.
  `<work_dir>/<workspace_id>` is now refused with `work_dir_denied` wherever
  `work_dir` itself would be. The hole was present since the work-directory
  contract (ADR-0008).
- A path holding a NUL byte is refused (pathguard v0.2.0).

### Fixed

- **`make verify-release` now fails closed.** Its last block chained unzip, the
  packaged binary's `--version` and `spctl` with `&&` and ended the whole chain
  in `|| true`, so a zip that did not unpack or a binary that did not run exited
  0 and the upload proceeded. Each step is now judged on its own, the packaged
  binary's `--version` must contain the tag being released, and only the
  informational `spctl` line may be ignored. Matches the org template
  (CONVENTIONS.md §Code Signing → Verifying a release).

### Tests

- The per-tool contract tests fail when no tool is registered. They loop over
  the registered tools, and with an empty list every one of them passed without
  examining anything.

## [0.5.6] - 2026-09-21

### Security

- **`work_dir` may no longer be this server's own config directory.**
  Organization ADR-021 §4 closes the work-directory checks with "not a system
  location … and not the server's own config or state directory" →
  `work_dir_denied`, and the resolver has carried a `Denied` list for exactly
  that — but nothing populated it here, so it ran as its zero value. A caller
  could pass `work_dir = ~/.config/video-studio-mcp` and have ffmpeg write
  segments, concat lists and the rendered MP4 in among this server's own
  configuration, on a model's say-so. `~/.config/video-studio-mcp` and
  everything under it is now refused. The path comes from the same expression
  `resolveConfig` searches, so the denial cannot drift away from the location
  it protects, and the resolver is built in one place (`workDirResolver()`)
  that every tool reaches through `tools.Deps`.

## [0.5.5] - 2026-09-21

### Security

- **A symlink planted where the workspace goes no longer redirects the whole
  render outside `work_dir`.** The server opens each workspace as a containment
  root, but a root resolves its own path normally: if something had already put
  a symlink at `<work_dir>/<workspace_id>` — another tool with write access to
  `work_dir`, or code in a sandbox — every read and write, including the
  finished MP4, landed in the link's target while every result reported success
  and printed a path under `work_dir`. The workspace directory is now created
  through a root on `work_dir` and then checked by real path; a workspace that
  turns out to be a link is refused, naming the id and what it resolved to.
- **A symlink at the output path no longer gets its target overwritten by the
  render.** ffmpeg opens the final MP4 itself and cannot inherit the containment
  root, so a link left at `output/<name>.mp4` was followed and whatever it
  pointed at was overwritten with the video. The path is now cleared through the
  workspace root before ffmpeg is spawned, which removes the link and not its
  target, so the render always creates the file fresh.

## [0.5.4] - 2026-09-21

### Fixed

- **A file that is not in the workspace is reported with the path that was
  looked at.** The error used to read `openat narration.wav: no such file or
  directory` — a name relative to a directory the message did not mention. The
  workspace is a level below the `work_dir` the caller names, which is not where
  an agent naturally puts a file; the same bare sentence in voice-scribe sent a
  real agent off inventing a directory (2026-09-14). That fix reached the
  scribes and image-forge and not this server, which shares a workspace with
  voice-studio-mcp. Every workspace file operation now names the absolute path and says
  what the name is relative to.

### Documentation

- The architecture reference (en and ja) and a package comment still described a
  server default, `~/.video-studio`; there has been none since the work_dir
  contract.

## [0.5.3] - 2026-09-14

### Added

- `TestEveryRequiredNameIsDeclared` — a schema that lists a name in `required`
  without declaring it in `properties` makes a strict client refuse the whole
  tool list (Vertex AI: "schema at top-level requires unspecified property").
  data-toolbox-mcp shipped exactly that and broke a session outright; the
  existing contract test checked declared ⇒ required only, so the fleet is
  pinned in both directions now.

## [0.5.2] - 2026-09-14

### Fixed

- **The initialize `instructions` field never mentioned `work_dir`.** It is the
  first thing the model reads about this server — before any tool list — and it
  still described "a workspace directory you prepare" while every tool required
  an argument it did not name. It now states the contract: `work_dir` is the
  absolute path of a directory you can read back, required, with no default.

### Added

- `TestInstructionsNameTheWorkDirContract` — the schema and description tests
  walked `tools/list`; nothing walked what `initialize` returns (ADR-0008).

## [0.5.1] - 2026-09-13

### Fixed

- **The `~/.video-studio` root was announced as gone in 0.5.0 but was still
  half there**: `[workspace] workspace_dir` still decoded into a field no tool
  read, `doctor` still created the directory, the startup log still reported
  it, and `config.example.toml` still offered it as "the default root". The key
  is gone, and a config still carrying it now fails to load naming `work_dir`
  as the replacement.
- README and README.ja still told the caller to omit `work_dir` to get the
  server default. It is required and has no default.

### Added

- A contract test walking every registered tool: no retired name in a schema or
  a description, and `work_dir` required wherever it is declared. ADR-0008
  asked for this test and the release shipped without it.

## [0.5.0] - 2026-09-13

### Changed

- **Breaking: `workspace_root` is now `work_dir`, and `master` requires it.** It
  means the absolute path of a directory the caller can read back; the workspace
  is `<work_dir>/<workspace_id>/`, and it is the same directory the upstream
  media servers wrote into. A call still sending `workspace_root` (or
  `workspaceRoot` / `workspace_dir`) is refused with `work_dir_required` naming
  the replacement. See [ADR-0008](docs/en/adr/0008-work-dir-contract.md);
  organization ADR-021.
- **Breaking: the `~/.video-studio` default root is gone.** Omitting the argument
  used to write there, which no calling agent can open.
- A runtime may supply the directory instead of the model: the server reads
  `_meta["jp.nlink/work_dir"]` when the argument is absent. The argument wins.

### Added

- `work_dir_required`, `work_dir_invalid`, `work_dir_not_found`,
  `work_dir_not_writable`, `work_dir_denied` — five codes that say which part of
  the contract failed.

## [0.4.2] - 2026-08-31

### Changed

- The `workspace_root` argument now says plainly that the caller should pass a
  root it can read back: every result is returned as a path under that root, so
  a workspace the caller cannot open leaves it holding a path to nothing. Text
  only — the behaviour is unchanged.

## [0.4.1] - 2026-07-26

### Fixed

- **`--version` now works.** The binary only implemented a `version`
  subcommand, so `video-studio-mcp --version` failed with "unknown flag" — and
  the shared org homebrew formula template tests exactly that invocation, so
  `brew test video-studio-mcp` failed. `rootCmd.Version` is now set, which
  makes cobra provide the flag. The `version` subcommand is unchanged, and both
  spellings print the identical string (bare version, no "<name> version "
  prefix).

## [0.4.0] - 2026-07-26

### Added

- **Fade transitions** (ADR-0007). A page whose manifest `transition` is
  `"fade"` now fades out at its end while the next page fades in at its start,
  dipping to the canvas `background` colour — the field is no longer accepted
  and then ignored. Both fades render **inside each page's own duration**, so
  the total is still the sum of the audio durations and the chapter / caption
  timelines are untouched; the final concat remains a stream copy.
- `fade_seconds` — new `[video]` config key and per-call `master` argument
  (default `0.5`). Clamped so at least half of every page stays at full
  brightness (one fade ≤ duration/2, two ≤ duration/4 each); a fade shorter than
  one frame is dropped; `0` renders every boundary as a cut.
- `master` result now reports `fades_applied` (page boundaries rendered as a
  fade).

### Notes

- The last page's `transition` is ignored — it describes the boundary *into the
  next page*, and there is none. A trailing fade-out is an outro, deliberately
  left to a future option.
- Audio is never faded: narration must not be clipped, and the audio length is
  what defines a page's duration.
- A true cross-page dissolve (`xfade`) remains out of scope — it would overlap
  pages and break the exact-duration guarantee. See ADR-0007 for the analysis.

## [0.3.0] - 2026-07-12

### Removed

- **darwin/amd64 (Intel) pre-built binary.** macOS releases now ship
  **arm64 only**, per the org-wide policy (darwin is Apple-Silicon only; no
  universal binaries). Intel Mac users can build from source.

### Changed

- **Linux release archives are now `.tar.gz`** (darwin/windows remain `.zip`),
  per `nlink-jp/.github` CONVENTIONS.md §Release Archive Standard. Archives
  still bundle `LICENSE` + `README.md` + `FONTS_LICENSE` alongside the binary.
- **darwin code-signature identifier** is now the canonical `video-studio-mcp`
  (was `video-studio-mcp-darwin-arm64`), set via `codesign -i` so it stays
  stable after the archived binary is renamed to its canonical name.
- **Dropped the `-s -w` linker strip flags**, aligning `LDFLAGS` with the
  org-standard form; also avoids a false-positive antivirus quarantine of
  the stripped Windows binary during cross-build.

No change to the binary's behaviour — a packaging / build-config release.

## [0.2.1] - 2026-07-06

### Added

- MIT `LICENSE` file (the repository shipped without one). The `README` license
  sections now point to it.

### Changed

- Release zips bundle `LICENSE` and `FONTS_LICENSE` alongside the binary and
  README, so the embedded M PLUS 1p font's SIL OFL license travels with the
  distributed binary.

## [0.2.0] - 2026-07-06

### Added

- **Closed captions** (soft subtitle track): `master` takes `soft_captions: true`
  to embed each page's manifest `caption` as a toggleable `mov_text` track
  (per-page timed cues built as SRT, muxed at the concat step). Player-rendered,
  no font needed — complements burned-in `captions` (which stays visible in muted
  autoplay); enable either or both. Result reports `soft_caption_cues`. ADR-0006.

## [0.1.0] - 2026-07-06

First release. Presentation-video compositor MCP server: page manifest
(image + audio per page) → one narrated MP4, with per-page chapters, optional
burned-in captions, per-call canvas override, and async rendering.

### Added

- Phase 1 scaffold ported from `voice-studio-mcp` / `data-toolbox-mcp`:
  MCP stdio server skeleton (`jsonrpc`, `transport`, `mcpserver`, `logging`,
  `toolerr`), sectioned TOML config with strict decode, and `os.Root`-contained
  agent-prepared workspaces.
- `master` tool — builds one presentation video (MP4) from a page manifest:
  probes each page's audio duration, renders one H.264/AAC segment per page
  (still image looped for the audio's length, scaled + padded onto the canvas),
  and concatenates the segments by stream copy.
- Per-page **chapter markers** in the MP4 (default on; `chapters: false` to
  disable). Chapter title comes from the manifest `title` field, else `Page N`;
  boundaries follow the per-page durations (ffmetadata via the concat step).
- **Async rendering** (Phase 2): `master` takes `async: true` to render in the
  background and return a `job_id`; the new `check_job` tool reports state and
  page progress and, when done, the full result. Jobs are in-memory
  (`internal/job`), not persisted; `job_not_found` guides recovery (re-run
  master). ADR-0003.
- **Per-call canvas override** (Phase 2): `master` takes `width`/`height`/`fps`
  to override the output size for one render (even dims ≥16), so the same deck
  can be produced as 16:9 / 9:16 / 1:1 without touching server config. Invalid
  overrides fail fast with `invalid_arguments`. ADR-0005.
- **Intermediate cleanup** (Phase 2): per-page segments and caption PNGs under
  `output/tmp` are now discarded after a successful render; `keep_intermediates:
  true` retains them for debugging. (Previously `output/tmp` accumulated.)
- **Burned-in captions** (Phase 2): `master` takes `captions: true` to burn each
  page's manifest `caption` into the video (always-on; visible in muted
  autoplay). Rendered in Go with the bundled **M PLUS 1p** font (SIL OFL 1.1,
  `internal/caption`) to a transparent overlay and composited with ffmpeg's core
  `overlay` — no `drawtext`/libfreetype required. Styling via `[caption]` config;
  default off. ADR-0004.
- `get_usage` tool — embedded operating manual (`internal/tools/usage.md`),
  coherence-tested against the real tool/error/schema surface.
- Page manifest JSONL parser (`internal/manifest`) with strict decode and
  collected per-line validation errors.
- `doctor` subcommand — checks config, ffmpeg, ffprobe, and the workspace dir.
- Hermetic tests (no ffmpeg required) via a faked `Runner`; validated end to
  end against real ffmpeg on darwin.

### Notes

- Captions (`caption` field) and non-cut transitions (`transition: fade`) are
  accepted by the manifest but deferred to Phase 2 — captions require bundling a
  CJK font (Noto Sans JP / OFL). See the RFP.
