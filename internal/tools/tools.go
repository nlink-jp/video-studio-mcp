// Package tools implements the MCP tools exposed by video-studio-mcp.
//
// Every tool returns a compact JSON summary (paths, counts, durations) —
// never video bytes — to keep token cost low for LLM clients. The rendered
// file is played by the human user on this host.
package tools

import (
	"log/slog"

	"github.com/nlink-jp/mcptool"
	"github.com/nlink-jp/mcptool/job"
	"github.com/nlink-jp/mcptool/workdir"

	"github.com/nlink-jp/video-studio-mcp/internal/config"
	"github.com/nlink-jp/video-studio-mcp/internal/master"
	"github.com/nlink-jp/video-studio-mcp/internal/workspace"
)

// Deps carries the shared dependencies of all tools.
type Deps struct {
	Cfg *config.Config
	WS  *workspace.Manager
	// WorkDir resolves and validates the per-call work directory: the
	// argument, then the request's _meta, then an error (organization
	// ADR-021). Build it with workdir.New (mcptool); the zero value refuses
	// every call.
	WorkDir workdir.Resolver
	// Runner executes ffmpeg/ffprobe for the master tool (fake in tests).
	Runner master.Runner
	// Jobs tracks background (async) renders. Each runs under a ctx of the
	// manager's own, not the call's: a render outlives the call that started
	// it, and stops when the server does (serve.Run stops the manager).
	Jobs   *job.Manager[Progress]
	Logger *slog.Logger
}

// Register attaches all tools to the MCP server.
func Register(ms *mcptool.Server, d *Deps) error {
	if d.Logger == nil {
		d.Logger = slog.Default()
	}
	if d.Runner == nil {
		d.Runner = master.ExecRunner{}
	}
	if d.Jobs == nil {
		d.Jobs = NewJobs(d.Logger)
	}
	if err := registerGetUsage(ms, d); err != nil {
		return err
	}
	if err := registerMaster(ms, d); err != nil {
		return err
	}
	return registerCheckJob(ms, d)
}

// NewJobs is the async render manager: every render starts at once, as it
// always did (no queue), up to mcptool's 128 live renders (ADR-0012).
// A render's panic goes to logger with its stack.
func NewJobs(logger *slog.Logger) *job.Manager[Progress] {
	return job.New[Progress](job.Options{Unbounded: true, Logger: logger})
}
