package cmd

import (
	"log/slog"
	"os"
	"path/filepath"

	"github.com/nlink-jp/mcptool/workdir"
	"github.com/nlink-jp/pathguard"
	pgwd "github.com/nlink-jp/pathguard/workdir"

	"github.com/nlink-jp/video-studio-mcp/internal/config"
	"github.com/nlink-jp/video-studio-mcp/internal/master"
	"github.com/nlink-jp/video-studio-mcp/internal/tools"
	"github.com/nlink-jp/video-studio-mcp/internal/workspace"
)

// newToolDeps assembles what every tool shares. It is the only place
// tools.Deps is built, which is what makes the work-directory resolver below
// impossible for a tool added later to forget: no tool constructs a Resolver
// of its own, they all read Deps.WorkDir.
//
// The async renders run under the job manager's own ctx (mcptool/job), which
// serve.Run stops on the server's way out.
func newToolDeps(cfg *config.Config, logger *slog.Logger) *tools.Deps {
	wd := workDirResolver()
	return &tools.Deps{
		Cfg: cfg,
		// workspace judges a file by the reason's sentence alone.
		WS: workspace.NewManager(wd.CheckBeneath, func(raw, resolved string) string {
			_, why := wd.LocalPath(raw, resolved)
			return why
		}),
		WorkDir: wd,
		Runner:  master.ExecRunner{},
		Jobs:    tools.NewJobs(logger),
		Logger:  logger,
	}
}

// workDirResolver builds the per-call work-directory resolver, denying this
// server's own directories.
//
// A work directory is the caller's, not ours (organization ADR-021 §4: "not a
// system location … and not the server's own config or state directory" →
// `work_dir_denied`). Without the denial a caller could name our config
// directory as its workspace root and have ffmpeg write segments, concat lists
// and the rendered MP4 in among our own configuration, on a model's say-so.
func workDirResolver() workdir.Resolver {
	var protected []pathguard.Place
	for _, d := range serverOwnedDirs() {
		protected = append(protected, pathguard.ServerDir(d, ""))
	}
	return workdir.New(pgwd.Options{Protected: protected, RequiredHint: workDirRequiredHint})
}

// workDirRequiredHint is this server's sentence for work_dir_required: why
// the directory has to be one the caller can read back.
const workDirRequiredHint = "Results come back as paths, and a path you cannot open is worth nothing."

// serverOwnedDirs lists this server's own config and state directories.
//
// There is one: the config directory. This server keeps no state on disk — it
// is a pure compositor, every byte it produces goes under the caller's
// `work_dir`, and the `~/.video-studio` default root that used to exist was
// deleted when ADR-021 was adopted. If a state directory is ever
// reintroduced it belongs here. An empty one (no home) is passed on, and
// refuses every call rather than protecting nothing.
func serverOwnedDirs() []string {
	return []string{configDir()}
}

// configDir is where this server keeps its own config.toml.
//
// resolveConfig searches it and workDirResolver denies it, through this one
// expression: spelling the path twice is how a denial drifts away from the
// location it was meant to protect. Empty when the home directory cannot be
// determined.
func configDir() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".config", "video-studio-mcp")
}
