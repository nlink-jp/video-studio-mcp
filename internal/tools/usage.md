# video-studio-mcp — how to use this server

This server assembles a **narrated presentation video** (MP4) from a page
manifest: each page pairs a still **image** with its **audio**, and the pages
are concatenated in order. It is a **pure compositor** — it does not create
slides or synthesize speech. You (the agent) prepare the slides (render each
page to an image with your own tools) and the audio (e.g. via
**voice-studio-mcp**), place them in a workspace, and this server muxes and
concatenates them with ffmpeg. Tools return compact JSON (paths, counts,
durations) — never video bytes; the produced file is played by the human user
on this host.

## Workspace model (read this first)

All render state lives in a workspace: `<work_dir>/<workspace_id>/`

```
<manifest>.jsonl   page manifest        (you write this)
images/…           page still images    (you place these)
audio/…            page audio files     (you place these)
output/            rendered mp4 + tmp    (server-written)
```

- `workspace_id`: `[a-zA-Z0-9_-]{1,64}`, one per deck / presentation.
- `work_dir` (**required** on the `master` tool): the **absolute path of a
  directory you can read back** — your session or working directory. You place
  the images, audio and manifest under it, and the finished MP4 comes back as a
  path under it, so a directory you cannot open leaves you holding a path to
  nothing. There is no default: it must already exist, and nothing here expands
  `~` or resolves a relative path. Your runtime may supply it by setting
  `_meta["jp.nlink/work_dir"]` on the call; the argument wins.
- **Pass the same `work_dir` the upstream servers used**: image-forge renders the
  page images and voice-studio synthesizes the audio under one directory, and
  this server muxes what it finds there.
- Image/audio paths in the manifest are **relative to the workspace**.
  Images are PNG or JPG up to 8192×8192 pixels, decoded before rendering
  (anything else, whatever its name, is `invalid_manifest`); audio is WAV, MP3, M4A/MP4/MOV, FLAC, Ogg/Opus,
  AAC, WebM/MKA, AIFF, CAF, W64, AU, AC3 or WMA — a file whose contents are a
  playlist or a concat list is refused.
- The server never reads or writes outside the workspace (kernel-enforced;
  symlinks inside the workspace that point outside fail with
  `path_not_allowed`). The workspace directory itself must be a real directory:
  if `<work_dir>/<workspace_id>` is a symlink, the call is refused with
  `path_not_allowed` rather than run against the link's target.
- A manifest, image or audio that is a `.env`, lies in this server's config
  directory, or is where a link directly inside a credential directory points
  is refused with `path_not_allowed` before it is read, whether or not it
  exists. So is an image or audio whose path holds `%` — its name or your
  `work_dir` — which ffmpeg would read as a pattern: rename the file, or use a
  `work_dir` without `%`.

## Render flow

1. Render each presentation page to an image (PNG/JPG) and place it in the
   workspace (e.g. `images/p01.png`).
2. Synthesize each page's narration audio and place it in the workspace (e.g.
   `audio/p01.wav`) — voice-studio-mcp is the intended source.
3. Write the page manifest JSONL (one page per line, in presentation order).
4. `master` — muxes each page (image looped for its audio's duration) and
   concatenates the pages into `output/<name>.mp4`. Returns the path, page
   count, and total duration.
   - For a long deck, pass `async: true`: `master` returns a `job_id`
     immediately and renders in the background. Poll `check_job` with that
     `job_id` for progress (`state`, pages done/total) and, once `state` is
     `done`, the same result payload `master` returns synchronously. `state`
     is `running`, `done`, `failed` or `cancelled` (the server shut down while
     the render ran; `error` says so). At most 128 renders run at once.

## Page manifest JSONL (one page per line)

```jsonl
{"image":"images/p01.png","audio":"audio/p01.wav","title":"導入"}
{"image":"images/p02.png","audio":"audio/p02.wav","caption":"見出し","transition":"cut"}
```

Fields: `image` (required; workspace-relative still image), `audio`
(required; workspace-relative narration audio — its duration sets the page's
on-screen time), `title` (optional; the page's **chapter-marker** name —
defaults to `Page N`), `caption` (optional; shown via `master`'s `captions`
(burned-in) and/or `soft_captions` (toggleable track) — ignored when both are
off), `transition` (optional; how this page joins the **next** one — `cut`
default, or `fade`; ignored on the last page).

Blank lines and lines starting with `#` are ignored.

## Output

`output/<name>.mp4` — H.264 / AAC / yuv420p, 1920×1080 @ 30fps by default
(configurable). Each page is letter/pillar-boxed onto the canvas; total
duration is the sum of the page audio durations. Defaults are chosen for broad
playback compatibility (QuickTime, browsers, social platforms).

By default the MP4 carries one **chapter marker per page** (title from the
manifest `title` field, else `Page N`), so viewers can jump between slides in
players that support chapters. Pass `chapters: false` to `master` to disable.

The manifest `caption` can be shown two independent ways (both default off):

- `captions: true` — **burn it into the video** (always-on pixels, good for
  muted autoplay). Rendered with a bundled Japanese font and composited onto
  the frame; text wraps to the canvas width; styling from the `[caption]` config.
- `soft_captions: true` — embed it as a **toggleable closed-caption track**
  (`mov_text`), which the viewer turns on/off and the player renders (no font
  needed). Hidden by default in muted social autoplay.

Enable both for burned-in pixels plus a selectable track. The result reports
`captions_burned` and `soft_caption_cues` (pages that contributed to each).

**Fade transitions**: a page whose `transition` is `"fade"` fades out at its end
and the next page fades in at its start, dipping to the canvas background
colour. The fade happens **inside each page's own duration**, so total duration,
chapter markers, and caption timing are unaffected — but the narration keeps
playing while the image dims, so keep a little trailing silence in the audio if
that matters. `fade_seconds` (default 0.5, or `[video] fade_seconds`) sets the
length; it is clamped so at least half of every page stays at full brightness,
and `0` turns every boundary back into a cut. The last page's `transition` is
ignored — there is no next page. The result reports `fades_applied` (boundaries
rendered as a fade). Audio is never faded.

**Canvas override**: pass `width`/`height`/`fps` to override the output size for
one render (dimensions must be even, from 16 to 8192). Produce the same deck as `16:9`
(1920×1080), `9:16` vertical (1080×1920), or `1:1` (1080×1080) without changing
server config. Images are always letter/pillar-boxed to fit, so mixed source
sizes never distort.

**Intermediates**: the per-page segments, caption PNGs and ffmpeg's lists are
made in a private directory under the user cache directory, outside the
workspace, and discarded. Pass
`keep_intermediates: true` to have them copied into `output/tmp` (debugging;
on success and on failure).

## Error recovery

| code | action |
|------|--------|
| invalid_manifest | fix every entry in details.errors (missing image/audio, unknown key/transition, empty manifest), or replace the image details names with a PNG or JPEG, retry |
| manifest_incomplete | place the missing files listed in details.missing into the workspace, then retry |
| ffmpeg_not_found | the user must install ffmpeg (ffprobe ships with it) |
| ffmpeg_failed | inspect details.stderr_tail; a bad image/audio input → fix that page, retry |
| probe_failed | the page audio is unreadable by ffprobe; re-supply that audio file |
| caption_failed | a caption could not be rendered; check the `[caption]` config (e.g. font_color/box_color) |
| path_not_allowed | use workspace-relative asset paths; symlinks out of the workspace are rejected, and so is a manifest, image or audio that is a `.env`, lies in this server's config directory, or is where a link directly inside a credential directory points (whether or not it exists) |
| work_dir_required | no `work_dir` argument and no `_meta` hint — pass the absolute path of a directory you can read back |
| work_dir_invalid | not absolute, started with `~`, or contained `..` |
| work_dir_not_found | not there, or not a directory — it is yours, so this is a typo; the server does not create it |
| work_dir_not_writable | the server cannot write there (checked on macOS and Linux only; on Windows this code is never returned, and such a directory fails later, at the first write) |
| work_dir_denied | a system location, your home directory itself, a credential or agent-control location (or where a link directly inside one points), this server's own config directory (`~/.config/video-studio-mcp`) — under any spelling — or the home directory cannot be determined, for `work_dir` and for the workspace directory `<work_dir>/<workspace_id>` it would use; `details.reason` says which: `system_dir`, `home_dir`, `sensitive_path`, `server_dir`, `home_unknown`, `unconfigured`, `unresolvable_path` |
| invalid_workspace_id | match [a-zA-Z0-9_-]{1,64} |
| workspace_failed | a file in the workspace could not be opened, written or created, or a page file was removed while the render ran — check that work_dir and the page files are still there, writable and have room, then retry |
| job_not_found | the server restarted (async jobs are in-memory); re-run master (it re-renders from the same workspace) |
| invalid_arguments | an argument is unknown (names match exactly, case included), of the wrong type, empty or malformed (a render override out of range, an `output_name` with a path); details.argument names it — fix it as the message says |
| missing_argument | a required argument (`workspace_id`, `manifest_path`, `job_id`) was left out or null; details.argument names it — pass it |
| too_many_jobs | 128 async renders are running — wait for some to finish (`check_job`), then submit again |
| shutting_down | the server is on its way out and takes no new render — retry once it is back |
| render_failed | an async render failed in a way nothing else classified, or was cancelled (`state: cancelled`) — read the message; re-run master |
| internal_error | the server could not encode a result, or failed in a way nothing classified — report it; the call itself was not at fault |
