// Command proton-mail-mcp is a stdio MCP server for Proton Mail. It runs the
// pinned proton executable, which it expects at backend/proton next to its own
// executable (go run ./tools/backendfetch --target . puts it there), and checks
// it against backend.lock.json before it serves anything.
//
//	proton-mail-mcp [--profile NAME] [--download-dir DIR]
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Ezopek/proton-mail-mcp/internal/backendlock"
	"github.com/Ezopek/proton-mail-mcp/internal/server"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "proton-mail-mcp: %v\n", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("proton-mail-mcp", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	profile := fs.String("profile", "", "profile of the signed-in account (default: the backend's own default)")
	dir := fs.String("download-dir", "", "absolute path of the directory attachments are saved to (default: ~/Downloads/proton-mail-mcp)")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("%w\nusage: proton-mail-mcp [--profile NAME] [--download-dir DIR]", err)
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	if *dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return fmt.Errorf("no --download-dir given and no home directory: %w", err)
		}
		*dir = filepath.Join(home, "Downloads", "proton-mail-mcp")
	}
	resolved, err := server.ResolveDir(*dir)
	if err != nil {
		return err
	}
	exe, err := backend()
	if err != nil {
		return err
	}
	return server.New(server.Config{Exe: exe, Profile: *profile, DownloadDir: resolved}).Run(ctx, &mcp.StdioTransport{})
}

// backendName is the file name of the locked executable under backend/: the
// lock's member for the platform (proton.exe on Windows).
func backendName(goos string) string {
	if goos == "windows" {
		return "proton.exe"
	}
	return "proton"
}

// backendPath is where the locked executable lives: backend/<member> in the
// directory of the program at self.
func backendPath(self, goos string) string {
	return filepath.Join(filepath.Dir(self), "backend", backendName(goos))
}

// backend returns the path of the locked proton executable after checking its
// hash against the lock.
func backend() (string, error) {
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	if self, err = filepath.EvalSymlinks(self); err != nil {
		return "", err
	}
	exe := backendPath(self, runtime.GOOS)
	lock, err := backendlock.Embedded()
	if err != nil {
		return "", err
	}
	if err := lock.VerifyFile("", exe); err != nil {
		return "", fmt.Errorf("%w (run: go run ./tools/backendfetch --target <directory of this program>)", err)
	}
	return exe, nil
}
