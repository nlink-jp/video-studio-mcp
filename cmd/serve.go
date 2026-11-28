package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/nlink-jp/video-studio-mcp/internal/config"
	"github.com/nlink-jp/video-studio-mcp/internal/job"
	"github.com/nlink-jp/video-studio-mcp/internal/logging"
	"github.com/nlink-jp/video-studio-mcp/internal/mcpserver"
	"github.com/nlink-jp/video-studio-mcp/internal/tools"
	"github.com/nlink-jp/video-studio-mcp/internal/transport"
)

var serveCmd = &cobra.Command{
	Use:   "serve",
	Short: "Start the MCP stdio server",
	Long:  "Read JSON-RPC messages from stdin and serve MCP tool calls. This is the default when no subcommand is given.",
	RunE:  runServe,
}

func runServe(cmd *cobra.Command, args []string) error {
	cfg, _, err := resolveConfig(configPath)
	if err != nil {
		return err
	}

	logger, logFile, err := logging.Setup(cfg.Server.LogLevel, cfg.Server.LogFile)
	if err != nil {
		return err
	}
	if logFile != nil {
		defer logFile.Close()
	}

	ctx, cancel := notifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	tr := transport.NewStdioTransport(serveStdin, serveStdout)
	srv := mcpserver.New("video-studio-mcp", Version, tr, logger)
	srv.SetInstructions(tools.Instructions)
	// Async renders run under a ctx of their own beneath the server's,
	// cancelled and drained once Serve returns (drainJobs).
	jobCtx, cancelJobs := context.WithCancel(ctx)
	deps := newToolDeps(jobCtx, cfg, logger)
	deps.Jobs = job.NewManager()
	tools.Register(srv, deps)

	logger.Info("serving MCP over stdio", "version", Version)
	// Serve returns nil for EOF and for a signal's cancellation.
	err = srv.Serve(ctx)
	drainJobs(cancelJobs, deps.Jobs, logger)
	return err
}

// jobDrain bounds how long the server waits, on its way out, for cancelled
// renders to unwind.
const jobDrain = 30 * time.Second

// drainJobs cancels the async renders and waits for them to unwind, so each
// kills its ffmpeg and sweeps its private directory before the process exits.
// A client that closed stdin can no longer collect a render's result, so EOF
// cancels them as a signal does.
func drainJobs(cancel context.CancelFunc, jobs interface{ Wait(time.Duration) bool }, logger *slog.Logger) {
	cancel()
	if !jobs.Wait(jobDrain) {
		logger.Warn("cancelled renders did not finish within the drain bound", "bound", jobDrain)
	}
}

// notifyContext is signal.NotifyContext, and serveStdin and serveStdout the
// process's streams; tests stand in for them.
var (
	notifyContext           = signal.NotifyContext
	serveStdin    io.Reader = os.Stdin
	serveStdout   io.Writer = os.Stdout
)

// resolveConfig loads the explicit config path, or searches the default
// locations, or falls back to built-in defaults. The second return value is
// the file actually used ("" for defaults).
func resolveConfig(explicit string) (*config.Config, string, error) {
	if explicit != "" {
		cfg, err := config.Load(explicit)
		return cfg, explicit, err
	}
	candidates := []string{"config.toml"}
	if dir := configDir(); dir != "" {
		candidates = []string{filepath.Join(dir, "config.toml"), "config.toml"}
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			cfg, err := config.Load(c)
			return cfg, c, err
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, "", fmt.Errorf("stat %s: %w", c, err)
		}
	}
	return config.Default(), "", nil
}

func init() {
	rootCmd.AddCommand(serveCmd)
	rootCmd.RunE = runServe
}
