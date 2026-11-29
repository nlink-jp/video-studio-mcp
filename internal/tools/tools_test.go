package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/nlink-jp/mcp/client"
	"github.com/nlink-jp/mcptool"
	"github.com/nlink-jp/mcptool/tooltest"
	"github.com/nlink-jp/mcptool/workdir"
	"github.com/nlink-jp/pathguard"
	pgwd "github.com/nlink-jp/pathguard/workdir"

	"github.com/nlink-jp/video-studio-mcp/internal/config"
	"github.com/nlink-jp/video-studio-mcp/internal/master"
	"github.com/nlink-jp/video-studio-mcp/internal/toolerr"
	"github.com/nlink-jp/video-studio-mcp/internal/workspace"
)

// The home directory is a temporary one for every test here: a render makes its
// private directory under the user cache directory, which is under $HOME.
func TestMain(m *testing.M) {
	home, err := os.MkdirTemp("", "video-studio-tools-test-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	_ = os.Setenv("HOME", home)
	code := m.Run()
	_ = os.RemoveAll(home)
	os.Exit(code)
}

// pngImage is a page image the renderer can decode (it refuses anything else).
var pngImage = func() string {
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		panic(err)
	}
	return b.String()
}()

// fakeRunner returns a canned duration for ffprobe and materializes the output
// file for ffmpeg, so tests need neither binary.
type fakeRunner struct{}

func (fakeRunner) Run(ctx context.Context, name string, args []string) ([]byte, []byte, int, error) {
	for _, a := range args {
		if a == "-show_entries" {
			return []byte("1.000\n"), nil, 0, nil
		}
	}
	out := args[len(args)-1]
	_ = os.WriteFile(out, []byte("x"), 0o644)
	return nil, nil, 0, nil
}

type harness struct {
	t   *testing.T
	d   *Deps
	def *workspace.Manager
}

// testResolver is the production resolver with serverDir as this server's
// own directory.
func testResolver(serverDir string) workdir.Resolver {
	return workdir.New(pgwd.Options{Protected: []pathguard.Place{pathguard.ServerDir(serverDir, "")},
		RequiredHint: "Results come back as paths, and a path you cannot open is worth nothing."})
}

// testDeps are the tools' dependencies with a fake ffmpeg and serverDir as
// this server's own directory.
func testDeps(t testing.TB, serverDir string) *Deps {
	t.Helper()
	cfg := config.Default()
	cfg.Video.FFmpegPath = "/bin/ls"
	cfg.Video.FFprobePath = "/bin/ls"
	resolver := testResolver(serverDir)
	wsm := workspace.NewManager(resolver.CheckBeneath, func(raw, resolved string) string {
		_, why := resolver.LocalPath(raw, resolved)
		return why
	})
	d := &Deps{Cfg: cfg, WS: wsm, WorkDir: resolver, Runner: fakeRunner{}, Jobs: NewJobs(nil)}
	t.Cleanup(func() { d.Jobs.Stop(); d.Jobs.Wait(5 * time.Second) })
	return d
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	d := testDeps(t, t.TempDir())
	h := &harness{t: t, d: d, def: d.WS}
	// The floor under every per-tool loop: with no tools registered, each
	// contract would pass without having examined anything.
	if len(h.tools()) == 0 {
		t.Fatal("no tools are registered, so every per-tool contract would pass without examining one")
	}
	return h
}

// server is the production registry over d.
func (h *harness) server(t testing.TB) *mcptool.Server {
	ms, err := mcptool.New(mcptool.Info{Name: "video-studio-mcp", Version: "test", Instructions: Instructions}, mcptool.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := Register(ms, h.d); err != nil {
		t.Fatal(err)
	}
	return ms
}

// tools is the real tools/list answer.
func (h *harness) tools() []client.Tool {
	h.t.Helper()
	list, err := tooltest.Open(h.t, h.server).ListTools(context.Background())
	if err != nil {
		h.t.Fatal(err)
	}
	return list.Tools
}

// call runs a tool's handler with args decoded into its struct, names
// spelt exactly as declared (mcptool refuses any other when served).
func (h *harness) call(name string, args map[string]any) (any, error) {
	h.t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		h.t.Fatal(err)
	}
	switch name {
	case "master":
		return callTool(h.t, h.d.master, raw)
	case "check_job":
		return callTool(h.t, h.d.checkJob, raw)
	}
	h.t.Fatalf("call: no handler for %q", name)
	return nil, nil
}

// callTool decodes raw into the handler's argument struct — every top-level
// name must be a declared one, spelt exactly — and runs it.
func callTool[A any](t testing.TB, f func(context.Context, A) (any, error), raw []byte) (any, error) {
	t.Helper()
	var names map[string]json.RawMessage
	if err := json.Unmarshal(raw, &names); err != nil {
		t.Fatal(err)
	}
	st := reflect.TypeOf((*A)(nil)).Elem()
	for name := range names {
		found := false
		for i := 0; i < st.NumField(); i++ {
			if tag, _, _ := strings.Cut(st.Field(i).Tag.Get("json"), ","); tag == name {
				found = true
			}
		}
		if !found {
			t.Fatalf("callTool: %q is not a declared argument name (names match exactly when served)", name)
		}
	}
	var a A
	if err := json.Unmarshal(raw, &a); err != nil {
		t.Fatalf("callTool: %s: %v", raw, err)
	}
	return f(context.Background(), a)
}

// seedDeck prepares an agent-style workspace under a fresh project directory
// and returns its root.
func seedDeck(t *testing.T, wsID string) string {
	t.Helper()
	// The resolved spelling: the server validates the work directory down to
	// it and builds every path it returns from that.
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(root, wsID)
	for _, d := range []string{"images", "audio"} {
		if err := os.MkdirAll(filepath.Join(base, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	man := `{"image":"images/p01.png","audio":"audio/p01.wav"}` + "\n" +
		`{"image":"images/p02.png","audio":"audio/p02.wav"}` + "\n"
	writeFile(t, filepath.Join(base, "deck.jsonl"), man)
	for _, n := range []string{"p01", "p02"} {
		writeFile(t, filepath.Join(base, "images", n+".png"), pngImage)
		writeFile(t, filepath.Join(base, "audio", n+".wav"), "aud")
	}
	return root
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestMasterWorkDir pins the core contract: the server renders in the
// workplace the agent prepared, and leaves the default root untouched.
func TestMasterWorkDir(t *testing.T) {
	h := newHarness(t)
	root := seedDeck(t, "deck")

	out, err := h.call("master", map[string]any{
		"workspace_id":  "deck",
		"work_dir":      root,
		"manifest_path": "deck.jsonl",
	})
	if err != nil {
		t.Fatalf("master: %v", err)
	}
	res := out.(master.Result)
	if res.Pages != 2 || res.DurationSeconds < 1.99 || res.DurationSeconds > 2.01 {
		t.Errorf("result: %+v", res)
	}
	// Chapters default to on.
	if res.Chapters != 2 {
		t.Errorf("chapters (default on): %d", res.Chapters)
	}
	if !strings.HasPrefix(res.MasterPath, root) || filepath.Base(res.MasterPath) != "deck.mp4" {
		t.Errorf("master path %q not under work_dir", res.MasterPath)
	}
	if _, err := os.Stat(res.MasterPath); err != nil {
		t.Errorf("output not written: %v", err)
	}
}

func TestMasterManifestIncomplete(t *testing.T) {
	h := newHarness(t)
	root := seedDeck(t, "deck")
	// Remove page 2's audio.
	if err := os.Remove(filepath.Join(root, "deck", "audio", "p02.wav")); err != nil {
		t.Fatal(err)
	}
	_, err := h.call("master", map[string]any{
		"workspace_id":  "deck",
		"work_dir":      root,
		"manifest_path": "deck.jsonl",
	})
	var te *mcptool.Error
	if !errors.As(err, &te) || te.Code != toolerr.CodeManifestIncomplete {
		t.Fatalf("want manifest_incomplete, got %v", err)
	}
}

func TestMasterSymlinkRejected(t *testing.T) {
	h := newHarness(t)
	root := seedDeck(t, "deck")
	outside := t.TempDir()
	target := filepath.Join(outside, "secret.png")
	writeFile(t, target, "x")
	img := filepath.Join(root, "deck", "images", "p01.png")
	if err := os.Remove(img); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, img); err != nil {
		t.Fatal(err)
	}
	_, err := h.call("master", map[string]any{
		"workspace_id":  "deck",
		"work_dir":      root,
		"manifest_path": "deck.jsonl",
	})
	if !errors.Is(err, mcptool.NewError(toolerr.CodePathNotAllowed, "")) {
		t.Fatalf("want path_not_allowed, got %v", err)
	}
}

func TestMasterInvalidManifest(t *testing.T) {
	h := newHarness(t)
	root := seedDeck(t, "deck")
	writeFile(t, filepath.Join(root, "deck", "bad.jsonl"), `{"image":"a.png","audio":"a.wav","bogus":1}`)
	_, err := h.call("master", map[string]any{
		"workspace_id":  "deck",
		"work_dir":      root,
		"manifest_path": "bad.jsonl",
	})
	if !errors.Is(err, mcptool.NewError(toolerr.CodeInvalidManifest, "")) {
		t.Fatalf("want invalid_manifest, got %v", err)
	}
}

// The refusals master and check_job make before any work, answered whole
// through the served tools: left out (or null) is mcptool's
// missing_argument, present but empty or whitespace only is
// invalid_arguments, each naming the argument (ADR-0012).
func TestRefusalsAreAnsweredWhole(t *testing.T) {
	h := newHarness(t)
	root := seedDeck(t, "deck")
	cl := tooltest.Open(t, h.server)
	q := func(s string) string { b, _ := json.Marshal(s); return string(b) }
	for _, c := range []struct{ tool, args, want string }{
		{"master", `{"workspace_id":"deck","work_dir":` + q(root) + `}`, `{"code":"missing_argument","message":"missing required argument \"manifest_path\"","details":{"argument":"manifest_path"}}`},
		{"master", `{"workspace_id":"deck","work_dir":` + q(root) + `,"manifest_path":" "}`, `{"code":"invalid_arguments","message":"manifest_path is required","details":{"argument":"manifest_path"}}`},
		{"master", `{"workspace_id":"","work_dir":` + q(root) + `,"manifest_path":"deck.jsonl"}`, `{"code":"invalid_arguments","message":"workspace_id is required","details":{"argument":"workspace_id"}}`},
		{"master", `{"workspace_id":"deck","work_dir":` + q(root) + `,"manifest_path":"deck.jsonl","output_name":"a/b"}`, `{"code":"invalid_arguments","message":"output_name must be a plain file name, got \"a/b\"","details":{"argument":"output_name"}}`},
		{"master", `{"workspace_id":"deck","work_dir":` + q(root) + `,"manifest_path":"deck.jsonl","width":15}`, `{"code":"invalid_arguments","message":"invalid render override: width/height must be >= 16, got 15x1080","details":{"argument":"width"}}`},
		{"master", `{"workspace_id":"deck","work_dir":` + q(root) + `,"manifest_path":"deck.jsonl","height":1081}`, `{"code":"invalid_arguments","message":"invalid render override: width/height must be even, got 1920x1081","details":{"argument":"height"}}`},
		{"master", `{"workspace_id":"deck","work_dir":` + q(root) + `,"manifest_path":"deck.jsonl","fps":0}`, `{"code":"invalid_arguments","message":"invalid render override: fps must be >= 1, got 0","details":{"argument":"fps"}}`},
		{"master", `{"workspace_id":"deck","work_dir":` + q(root) + `,"manifest_path":"deck.jsonl","fade_seconds":11}`, `{"code":"invalid_arguments","message":"invalid render override: fade_seconds must be within [0, 10], got 11","details":{"argument":"fade_seconds"}}`},
		{"check_job", `{}`, `{"code":"missing_argument","message":"missing required argument \"job_id\"","details":{"argument":"job_id"}}`},
		{"check_job", `{"job_id":" "}`, `{"code":"invalid_arguments","message":"job_id is required","details":{"argument":"job_id"}}`},
		{"check_job", `{"job_id":"job_x"}`, `{"code":"job_not_found","message":"job \"job_x\" not found — jobs do not survive a server restart; re-run master (it re-renders from the same workspace)"}`},
	} {
		r := tooltest.Call(t, cl, c.tool, c.args)
		var b struct{ Text string }
		_ = json.Unmarshal(r.Content[0], &b)
		if !r.IsError || b.Text != c.want {
			t.Errorf("%s %s:\n got %s\nwant %s", c.tool, c.args, b.Text, c.want)
		}
	}
}

func TestMasterAsync(t *testing.T) {
	h := newHarness(t)
	root := seedDeck(t, "deck")

	out, err := h.call("master", map[string]any{
		"workspace_id":  "deck",
		"work_dir":      root,
		"manifest_path": "deck.jsonl",
		"async":         true,
	})
	if err != nil {
		t.Fatalf("master async: %v", err)
	}
	sub := out.(map[string]any)
	if sub["state"] != "running" || sub["pages"] != 2 {
		t.Fatalf("submit response: %+v", sub)
	}
	jobID, ok := sub["job_id"].(string)
	if !ok || jobID == "" {
		t.Fatalf("no job_id: %+v", sub)
	}

	// Poll check_job until the render finishes (fakeRunner is instant).
	var st Status
	for i := 0; i < 500; i++ {
		o, err := h.call("check_job", map[string]any{"job_id": jobID})
		if err != nil {
			t.Fatalf("check_job: %v", err)
		}
		st = o.(Status)
		if st.State != "queued" && st.State != "running" {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	if st.State != "done" {
		t.Fatalf("job did not complete: %+v", st)
	}
	res := st.Result.(master.Result)
	if res.Pages != 2 || res.Chapters != 2 {
		t.Errorf("result: %+v", res)
	}
	if _, err := os.Stat(res.MasterPath); err != nil {
		t.Errorf("async output not written: %v", err)
	}
}

func TestCheckJobNotFound(t *testing.T) {
	h := newHarness(t)
	_, err := h.call("check_job", map[string]any{"job_id": "job_deadbeef"})
	if !errors.Is(err, mcptool.NewError(toolerr.CodeJobNotFound, "")) {
		t.Fatalf("want job_not_found, got %v", err)
	}
}

func TestMasterCanvasOverride(t *testing.T) {
	h := newHarness(t)
	root := seedDeck(t, "deck")
	out, err := h.call("master", map[string]any{
		"workspace_id":  "deck",
		"work_dir":      root,
		"manifest_path": "deck.jsonl",
		"width":         1080,
		"height":        1920,
		"fps":           24,
	})
	if err != nil {
		t.Fatalf("master: %v", err)
	}
	res := out.(master.Result)
	if res.Width != 1080 || res.Height != 1920 || res.FPS != 24 {
		t.Errorf("canvas override not applied: %+v", res)
	}
}

func TestMasterInvalidOverride(t *testing.T) {
	h := newHarness(t)
	root := seedDeck(t, "deck")
	_, err := h.call("master", map[string]any{
		"workspace_id":  "deck",
		"work_dir":      root,
		"manifest_path": "deck.jsonl",
		"width":         1081, // odd → rejected before rendering
	})
	var te *mcptool.Error
	if !errors.As(err, &te) || te.Code != toolerr.CodeInvalidArguments {
		t.Fatalf("want invalid_arguments, got %v", err)
	}
}

func TestMasterSoftCaptions(t *testing.T) {
	h := newHarness(t)
	root := seedDeck(t, "deck")
	man := `{"image":"images/p01.png","audio":"audio/p01.wav","caption":"字幕A"}` + "\n" +
		`{"image":"images/p02.png","audio":"audio/p02.wav","caption":"字幕B"}` + "\n"
	writeFile(t, filepath.Join(root, "deck", "deck.jsonl"), man)

	out, err := h.call("master", map[string]any{
		"workspace_id":  "deck",
		"work_dir":      root,
		"manifest_path": "deck.jsonl",
		"soft_captions": true,
	})
	if err != nil {
		t.Fatalf("master: %v", err)
	}
	res := out.(master.Result)
	if res.SoftCaptionCues != 2 {
		t.Errorf("soft_caption_cues: %d (want 2)", res.SoftCaptionCues)
	}
	if _, err := os.Stat(res.MasterPath); err != nil {
		t.Errorf("output missing: %v", err)
	}
}

func TestGetUsage(t *testing.T) {
	h := newHarness(t)
	r := tooltest.Call(t, tooltest.Open(t, h.server), "get_usage", `{}`)
	var b struct{ Text string }
	if r.IsError || json.Unmarshal(r.Content[0], &b) != nil {
		t.Fatalf("get_usage: %+v", r)
	}
	s := b.Text
	for _, want := range []string{"Workspace model", "Render flow", "Error recovery", "manifest"} {
		if !strings.Contains(s, want) {
			t.Errorf("usage missing %q", want)
		}
	}
}

// TestUsageCoherence pins usage.md against the real server surface.
func TestUsageCoherence(t *testing.T) {
	for _, tool := range []string{"master", "check_job"} {
		if !strings.Contains(usageMarkdown, "`"+tool+"`") {
			t.Errorf("usage.md does not reference tool %q", tool)
		}
	}
	for _, code := range []string{
		"invalid_manifest", "manifest_incomplete", "ffmpeg_not_found",
		"ffmpeg_failed", "probe_failed", "caption_failed", "path_not_allowed",
		"invalid_workspace_id", "job_not_found", "invalid_arguments", "missing_argument",
		"too_many_jobs", "shutting_down", "render_failed", "internal_error",
	} {
		if !strings.Contains(usageMarkdown, code) {
			t.Errorf("usage.md recovery table missing %q", code)
		}
	}
	for _, field := range []string{`"image"`, `"audio"`, `"title"`, `"caption"`, `"transition"`} {
		if !strings.Contains(usageMarkdown, field) {
			t.Errorf("usage.md manifest schema missing %s", field)
		}
	}
	// Render options an agent can pass; the manual is the only place a client
	// without the workflow skill can learn they exist.
	for _, opt := range []string{"chapters", "captions", "soft_captions", "fade_seconds", "keep_intermediates", "async"} {
		if !strings.Contains(usageMarkdown, opt) {
			t.Errorf("usage.md does not document the %q option", opt)
		}
	}
	if !strings.Contains(Instructions, "get_usage") {
		t.Errorf("instructions must point at get_usage")
	}
}
