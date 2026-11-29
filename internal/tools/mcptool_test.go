package tools

import (
	"context"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nlink-jp/mcptool/job"
	"github.com/nlink-jp/mcptool/tooltest"
)

// ADR-030 §7: the real tools against the three probe clients, and ADR-021
// §10's schema contract (master returns paths, so work_dir is required).
func TestTheProbesAndTheSchemaContract(t *testing.T) {
	h := newHarness(t)
	tooltest.ProbeMatrix(t, h.server)
	tooltest.SchemaContract(t, h.server(t), tooltest.Contract{PathTools: []string{"master"}})
}

// Every tool refuses an argument it does not declare, by name, and a
// declared name spelt in another case (encoding/json took it as the
// declared one before ADR-0012).
func TestEveryToolRefusesAnUndeclaredArgumentByName(t *testing.T) {
	h := newHarness(t)
	cl := tooltest.Open(t, h.server)
	for _, tool := range h.tools() {
		for _, c := range []struct{ args, name string }{
			{`{"no_such_argument":1}`, "no_such_argument"},
			{`{"Work_dir":"/tmp"}`, "Work_dir"},
		} {
			te, ok := tooltest.ToolError(tooltest.Call(t, cl, tool.Name, c.args))
			if !ok || te.Code != "invalid_arguments" || te.Details["argument"] != c.name {
				t.Errorf("%s %s: %+v", tool.Name, c.args, te)
			}
		}
	}
}

// The work directory comes from the argument or, left out, from _meta: a
// render that names it only in _meta writes there.
func TestTheWorkDirComesFromMeta(t *testing.T) {
	h := newHarness(t)
	root := seedDeck(t, "deck")
	cl := tooltest.Open(t, h.server)
	r, err := cl.CallTool(context.Background(), "master",
		json.RawMessage(`{"workspace_id":"deck","manifest_path":"deck.jsonl"}`), map[string]any{"jp.nlink/work_dir": root})
	if err != nil {
		t.Fatal(err)
	}
	var b struct{ Text string }
	_ = json.Unmarshal(r.Content[0], &b)
	if r.IsError || !strings.Contains(b.Text, root+"/deck/") {
		t.Errorf("_meta only: isError %v, %s", r.IsError, b.Text)
	}
	te, ok := tooltest.ToolError(tooltest.Call(t, cl, "master", `{"workspace_id":"deck","manifest_path":"deck.jsonl"}`))
	if !ok || te.Code != "work_dir_required" ||
		te.Message != "work_dir is required: pass the absolute path of a directory you can read back (your session or working directory). Results come back as paths, and a path you cannot open is worth nothing." {
		t.Errorf("neither: %+v", te)
	}
}

// check_job's answer, state by state, whole (migration policy §2.5): done
// fills the progress, a failure keeps its own code or is render_failed, and
// a cancellation is "cancelled" — it was recorded as failed.
func TestCheckJobAnswersEachState(t *testing.T) {
	at := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		snap job.Snapshot[Progress]
		want string
	}{
		{job.Snapshot[Progress]{ID: "j1", State: job.Running, Progress: Progress{Phase: "rendering", Done: 1, Total: 3}, QueuedAt: at, StartedAt: at},
			`{"job_id":"j1","state":"running","progress":{"phase":"rendering","done":1,"total":3},"started_at":"2026-11-29T10:00:00Z"}`},
		{job.Snapshot[Progress]{ID: "j2", State: job.Done, Progress: Progress{Phase: "finalizing", Done: 2, Total: 3}, Result: "r", QueuedAt: at, StartedAt: at, FinishedAt: at.Add(time.Minute)},
			`{"job_id":"j2","state":"done","progress":{"phase":"done","done":3,"total":3},"result":"r","started_at":"2026-11-29T10:00:00Z","finished_at":"2026-11-29T10:01:00Z"}`},
		{job.Snapshot[Progress]{ID: "j3", State: job.Failed, Progress: Progress{Phase: "rendering", Total: 3}, Err: errors.New("disk full"), QueuedAt: at, StartedAt: at, FinishedAt: at},
			`{"job_id":"j3","state":"failed","progress":{"phase":"rendering","done":0,"total":3},"error":{"code":"render_failed","message":"disk full"},"started_at":"2026-11-29T10:00:00Z","finished_at":"2026-11-29T10:00:00Z"}`},
		{job.Snapshot[Progress]{ID: "j4", State: job.Cancelled, Progress: Progress{Phase: "rendering", Total: 3}, Err: context.Canceled, QueuedAt: at, StartedAt: at, FinishedAt: at},
			`{"job_id":"j4","state":"cancelled","progress":{"phase":"rendering","done":0,"total":3},"error":{"code":"render_failed","message":"the render was cancelled: the server shut down while it ran"},"started_at":"2026-11-29T10:00:00Z","finished_at":"2026-11-29T10:00:00Z"}`},
		{job.Snapshot[Progress]{ID: "j5", State: job.Cancelled, CancelledBeforeStart: true, Progress: Progress{Phase: "starting", Total: 3}, Err: context.Canceled, QueuedAt: at, FinishedAt: at},
			`{"job_id":"j5","state":"cancelled","progress":{"phase":"starting","done":0,"total":3},"error":{"code":"render_failed","message":"the render was cancelled: the server shut down before it started"},"started_at":"2026-11-29T10:00:00Z","finished_at":"2026-11-29T10:00:00Z"}`},
	} {
		got, _ := json.Marshal(statusOf(c.snap))
		if string(got) != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.snap.ID, got, c.want)
		}
	}
	for err, want := range map[error]string{
		job.ErrTooMany: `{"code":"too_many_jobs","message":"too many renders are running (128); wait for some to finish (check_job) and submit again"}`,
		job.ErrStopped: `{"code":"shutting_down","message":"the server is shutting down and takes no new render"}`,
	} {
		got, _ := json.Marshal(submitError(err))
		if string(got) != want {
			t.Errorf("submitError(%v) = %s", err, got)
		}
	}
}

// Renders start at once, side by side, as they always did (no queue), and
// at most 128 are live (there was no limit).
func TestRendersStartAtOnceUpToTheLimit(t *testing.T) {
	jobs := NewJobs()
	t.Cleanup(func() { jobs.Stop(); jobs.Wait(5 * time.Second) })
	release := make(chan struct{})
	block := func(ctx context.Context, report func(Progress)) (any, error) {
		select {
		case <-release:
			return "ok", nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	var ids []string
	for i := 0; i < 128; i++ {
		id, err := jobs.Submit("master", Progress{}, block)
		if err != nil {
			t.Fatalf("render %d: %v", i, err)
		}
		ids = append(ids, id)
	}
	if _, err := jobs.Submit("master", Progress{}, block); !errors.Is(err, job.ErrTooMany) {
		t.Errorf("render 129: %v, want ErrTooMany", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for _, id := range ids[:2] {
		for {
			if s, _ := jobs.Get(id); s.State == job.Running {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s did not start while others ran", id)
			}
			time.Sleep(time.Millisecond)
		}
	}
	close(release)
}

// Every code toolerr declares is in usage.md's recovery table: an agent can
// act only on what the manual names. The codes are read from the source, so
// one added later is held to it too.
func TestUsageNamesEveryDeclaredCode(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "../toolerr/toolerr.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	fromMCPTool := map[string]string{"CodeInvalidArguments": "invalid_arguments", "CodeMissingArgument": "missing_argument"}
	n := 0
	for _, d := range file.Decls {
		g, ok := d.(*ast.GenDecl)
		if !ok || g.Tok != token.CONST {
			continue
		}
		for _, spec := range g.Specs {
			vs := spec.(*ast.ValueSpec)
			for i, name := range vs.Names {
				if !strings.HasPrefix(name.Name, "Code") || i >= len(vs.Values) {
					continue
				}
				var code string
				switch v := vs.Values[i].(type) {
				case *ast.BasicLit:
					code, _ = strconv.Unquote(v.Value)
				case *ast.SelectorExpr:
					code = fromMCPTool[v.Sel.Name]
				}
				if code == "" {
					t.Fatalf("%s: a value this test cannot read", name.Name)
				}
				n++
				if !strings.Contains(usageMarkdown, "| "+code+" |") {
					t.Errorf("usage.md's recovery table has no row for %s", code)
				}
			}
		}
	}
	if n < 20 {
		t.Fatalf("read %d codes; the test is watching too little", n)
	}
	if !strings.Contains(usageMarkdown, "| internal_error |") {
		t.Error("usage.md's recovery table has no row for mcptool's internal_error")
	}
}
