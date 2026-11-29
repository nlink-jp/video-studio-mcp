package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/nlink-jp/mcptool"
	"github.com/nlink-jp/mcptool/serve"
	"github.com/spf13/cobra"

	"github.com/nlink-jp/video-studio-mcp/internal/config"
	"github.com/nlink-jp/video-studio-mcp/internal/logging"
	"github.com/nlink-jp/video-studio-mcp/internal/tools"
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

	srv, deps, err := newServer(cfg, logger)
	if err != nil {
		return err
	}
	logger.Info("serving MCP over stdio", "version", Version)
	// serve.Run cancels the server's ctx on SIGINT and SIGTERM and returns
	// nil for EOF and for the signal. On its way out it stops the async
	// renders and waits up to jobDrain for them to unwind, so each kills its
	// ffmpeg and sweeps its private directory before the process exits; a
	// client that closed stdin can no longer collect a result, so EOF stops
	// them as a signal does (ADR-0012).
	return serve.Run(context.Background(), srv, serveOptions(deps, logger))
}

// serveOptions are serve.Run's options: the process's streams, the async
// renders as the background work to stop and drain, and the drain bound.
func serveOptions(deps *tools.Deps, logger *slog.Logger) serve.Options {
	return serve.Options{
		Stdin:        serveStdin,
		Stdout:       serveStdout,
		Background:   []serve.Background{deps.Jobs},
		DrainTimeout: jobDrain,
		Logger:       logger,
	}
}

// newServer is the one place the MCP server is built: mcptool's defaults
// (one call at a time, a queue of 256) are the values this server always ran
// with (ADR-0011, ADR-0012).
func newServer(cfg *config.Config, logger *slog.Logger) (*mcptool.Server, *tools.Deps, error) {
	srv, err := mcptool.New(mcptool.Info{Name: "video-studio-mcp", Version: Version, Instructions: tools.Instructions},
		mcptool.Options{Logger: logger})
	if err != nil {
		return nil, nil, err
	}
	deps := newToolDeps(cfg, logger)
	if err := tools.Register(srv, deps); err != nil {
		return nil, nil, err
	}
	return srv, deps, nil
}

// jobDrain bounds how long the server waits, on its way out, for stopped
// renders to unwind.
const jobDrain = 30 * time.Second

// serveStdin and serveStdout are the process's streams; tests stand in for
// them.
var (
	serveStdin  io.Reader = os.Stdin
	serveStdout io.Writer = os.Stdout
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
