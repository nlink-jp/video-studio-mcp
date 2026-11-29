package cmd

import (
	"bytes"
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"log/slog"
	"strings"
	"testing"

	"github.com/nlink-jp/mcptool/serve"

	"github.com/nlink-jp/video-studio-mcp/internal/config"
)

// One tool call at a time, and calls sent side by side wait rather than
// being refused: mcptool's defaults (one worker, a queue of 256), the values
// this server always ran with (ADR-0011). serve.go may set no Workers or
// QueueDepth of its own, in the literal or by a later assignment.
func TestNewServerKeepsTheOneCallAtATimeDefaults(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "serve.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	ast.Inspect(file, func(n ast.Node) bool {
		if as, ok := n.(*ast.AssignStmt); ok {
			for _, l := range as.Lhs {
				if sel, ok := l.(*ast.SelectorExpr); ok && (sel.Sel.Name == "Workers" || sel.Sel.Name == "QueueDepth") {
					t.Errorf("serve.go assigns .%s; the server assumes mcptool's defaults", sel.Sel.Name)
				}
			}
		}
		lit, ok := n.(*ast.CompositeLit)
		if !ok {
			return true
		}
		sel, ok := lit.Type.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "Options" {
			return true
		}
		if x, ok := sel.X.(*ast.Ident); !ok || x.Name != "mcptool" {
			return true
		}
		found = true
		for _, e := range lit.Elts {
			if kv, ok := e.(*ast.KeyValueExpr); ok {
				if k, ok := kv.Key.(*ast.Ident); ok && (k.Name == "Workers" || k.Name == "QueueDepth") {
					t.Errorf("newServer sets mcptool.Options.%s; the server assumes mcptool's defaults", k.Name)
				}
			}
		}
		return true
	})
	if !found {
		t.Fatal("no mcptool.Options literal in serve.go; the test is watching nothing")
	}
}

type brokenStdin struct{}

func (brokenStdin) Read([]byte) (int, error) { return 0, errors.New("broken stdin") }

// The repository's logger is the one mcptool writes to: a protocol warning
// lands there (stderr or the configured log file).
func TestTheServerLogsThroughTheRepositorysLogger(t *testing.T) {
	var log bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelWarn}))
	srv, _, err := newServer(config.Default(), logger)
	if err != nil {
		t.Fatal(err)
	}
	_ = serve.Run(context.Background(), srv, serve.Options{Stdin: brokenStdin{}, Stdout: &bytes.Buffer{}})
	if !strings.Contains(log.String(), "reading stdin failed") {
		t.Errorf("log = %q, want the protocol layer's warning", log.String())
	}
}
