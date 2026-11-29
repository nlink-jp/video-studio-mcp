package cmd

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"time"

	"github.com/nlink-jp/mcp"
	"github.com/nlink-jp/mcp/client"
	"github.com/nlink-jp/mcptool/serve"

	"github.com/nlink-jp/video-studio-mcp/internal/config"
	"github.com/nlink-jp/video-studio-mcp/internal/tools"
)

// withConfig points serve at an empty config file of its own (the defaults),
// so the developer's config never reaches the test.
func withConfig(t *testing.T) {
	t.Helper()
	cfgFile := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(cfgFile, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	orig := configPath
	configPath = cfgFile
	t.Cleanup(func() { configPath = orig })
}

// withStreams hands serve the given stdin and stdout.
func withStreams(t *testing.T, in io.Reader, out io.Writer) {
	t.Helper()
	origIn, origOut := serveStdin, serveStdout
	serveStdin, serveStdout = in, out
	t.Cleanup(func() { serveStdin, serveStdout = origIn, origOut })
}

// SIGINT and SIGTERM end the server through its ctx, even while stdin is
// open (server-migration §2), and both are the ones registered.
func TestASignalEndsTheServer(t *testing.T) {
	withConfig(t)
	orig := serve.NotifyContext
	t.Cleanup(func() { serve.NotifyContext = orig })
	var registered []os.Signal
	serve.NotifyContext = func(parent context.Context, sigs ...os.Signal) (context.Context, context.CancelFunc) {
		registered = sigs
		ctx, cancel := context.WithCancel(parent)
		go func() { time.Sleep(100 * time.Millisecond); cancel() }() // the signal arrives
		return ctx, cancel
	}
	inR, inW := io.Pipe()
	defer func() { _ = inW.Close() }()
	withStreams(t, inR, io.Discard)
	done := make(chan error, 1)
	go func() { done <- runServe(nil, nil) }()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("runServe: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the server did not end on the signal")
	}
	for _, want := range []os.Signal{syscall.SIGINT, syscall.SIGTERM} {
		if !slices.Contains(registered, want) {
			t.Errorf("%v is not among the signals that end the server: %v", want, registered)
		}
	}
}

// What serve runs opens with nlink-jp/mcp's client in the modern era, lists
// its three tools with the instructions, and returns nil once stdin ends.
func TestServeOpensWithTheModuleClient(t *testing.T) {
	withConfig(t)
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	withStreams(t, inR, outW)
	done := make(chan error, 1)
	go func() {
		done <- runServe(nil, nil)
		_ = outW.Close()
	}()
	conn, err := client.NewLineConn(outR, inW, func() { _ = inW.Close() }, client.LineOptions{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cl, err := client.Open(ctx, conn, client.Options{Client: mcp.Implementation{Name: "test", Version: "0"}})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if cl.Era() != mcp.EraModern || cl.Server().Name != "video-studio-mcp" || cl.Instructions() != tools.Instructions {
		t.Errorf("era %v, server %+v, instructions %q", cl.Era(), cl.Server(), cl.Instructions())
	}
	list, err := cl.ListTools(ctx)
	if err != nil || len(list.Tools) != 3 {
		t.Fatalf("tools/list = %+v, %v", list, err)
	}
	_ = cl.Close()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("runServe after EOF: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the server did not end when stdin closed")
	}
	_ = outR.Close()
}

// On its way out serve.Run stops the async renders and waits up to 30 s for
// them to unwind (each kills its ffmpeg and sweeps its private directory):
// the renders are the background work, and the bound is jobDrain.
func TestServeStopsAndDrainsTheRenders(t *testing.T) {
	deps := newToolDeps(config.Default(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	o := serveOptions(deps, nil)
	if len(o.Background) != 1 || o.Background[0] != serve.Background(deps.Jobs) {
		t.Errorf("background work %v, want the render jobs", o.Background)
	}
	if o.DrainTimeout != 30*time.Second || jobDrain != 30*time.Second {
		t.Errorf("drain bound %v", o.DrainTimeout)
	}
}
