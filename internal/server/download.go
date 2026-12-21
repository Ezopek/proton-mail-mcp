package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// ResolveDir checks that dir is absolute and returns it with every symlink
// resolved. The part that does not exist yet is kept as it is, so a directory
// that the first download will create can be resolved at start.
func ResolveDir(dir string) (string, error) {
	if !filepath.IsAbs(dir) {
		return "", fmt.Errorf("the download directory %q is not an absolute path", dir)
	}
	dir = filepath.Clean(dir)
	var rest []string
	for p := dir; ; p = filepath.Dir(p) {
		real, err := filepath.EvalSymlinks(p)
		if err == nil {
			for i := len(rest) - 1; i >= 0; i-- {
				real = filepath.Join(real, rest[i])
			}
			return real, nil
		}
		if !errors.Is(err, os.ErrNotExist) || p == filepath.Dir(p) {
			return "", fmt.Errorf("the download directory %q: %w", dir, err)
		}
		rest = append(rest, filepath.Base(p))
	}
}

type attachment struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Disposition string `json:"disposition"`
}

// downloadAttachments reads the message, then downloads the chosen attachments
// one at a time, each with --dest-dir set to the download directory. The
// backend reports only the name of the file it wrote, so every name is checked
// to be a file inside the directory before its path is returned.
func (b *backend) downloadAttachments(ctx context.Context, _ *mcp.CallToolRequest, in downloadInput) (*mcp.CallToolResult, any, error) {
	argv, err := b.cmd.Get(in.ID)
	if err != nil {
		return nil, nil, err
	}
	raw, err := b.json(ctx, argv)
	if err != nil {
		return nil, nil, err
	}
	var msg struct {
		Attachments []attachment `json:"attachments"`
	}
	if err := json.Unmarshal(raw, &msg); err != nil {
		return nil, nil, errors.New("proton returned a message that is not a JSON object")
	}
	chosen, err := choose(msg.Attachments, in.Names)
	if err != nil {
		return nil, nil, err
	}
	if err := os.MkdirAll(b.cfg.DownloadDir, 0o700); err != nil {
		return nil, nil, fmt.Errorf("cannot create the download directory: %w", err)
	}
	files := []string{}
	for _, a := range chosen {
		path, err := b.downloadOne(ctx, in.ID, a)
		if err != nil {
			if len(files) > 0 {
				err = fmt.Errorf("%w (already written: %s)", err, strings.Join(files, ", "))
			}
			return nil, nil, err
		}
		files = append(files, path)
	}
	out, err := json.Marshal(map[string][]string{"files": files})
	if err != nil {
		return nil, nil, err
	}
	return textResult(out), nil, nil
}

// choose picks the attachments to download: those of the given names, or, with
// no names, every one that is not inline. Asking for a name the message does not
// have, or for nothing to download, is an error.
func choose(all []attachment, names []string) ([]attachment, error) {
	var chosen []attachment
	if len(names) == 0 {
		for _, a := range all {
			if !strings.EqualFold(a.Disposition, "inline") {
				chosen = append(chosen, a)
			}
		}
		if len(chosen) == 0 {
			return nil, errors.New("the message has no attachment that is not inline")
		}
		return chosen, nil
	}
	for _, n := range names {
		before := len(chosen)
		for _, a := range all {
			if a.Name == n {
				chosen = append(chosen, a)
			}
		}
		if len(chosen) == before {
			return nil, fmt.Errorf("the message has no attachment named %q", n)
		}
	}
	return chosen, nil
}

// downloadOne downloads one attachment and returns the path of the file written.
func (b *backend) downloadOne(ctx context.Context, messageID string, a attachment) (string, error) {
	argv, err := b.cmd.Download(messageID, a.ID, b.cfg.DownloadDir)
	if err != nil {
		return "", err
	}
	raw, err := b.json(ctx, argv)
	if err != nil {
		return "", err
	}
	var written struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(raw, &written); err != nil || written.Name == "" {
		return "", errors.New("proton did not say which file it wrote")
	}
	return b.insideDownloadDir(written.Name)
}

// insideDownloadDir returns the path of the file the backend named, or an error
// when the name does not stay inside the download directory: it climbs out of it
// (../x), it is absolute, or the file is a symlink that leads out. The file must
// exist; the backend has just written it.
func (b *backend) insideDownloadDir(name string) (string, error) {
	dir := b.cfg.DownloadDir
	outside := fmt.Errorf("proton named the file %q, which is outside the download directory; it was not returned", name)
	if !filepath.IsLocal(name) {
		return "", outside
	}
	path := filepath.Join(dir, name)
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", fmt.Errorf("proton named the file %q, but it is not in the download directory: %w", name, err)
	}
	// Resolve the directory the same way: on Windows it may be spelled with 8.3 short names.
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", fmt.Errorf("the download directory cannot be resolved: %w", err)
	}
	if rel, err := filepath.Rel(realDir, real); err != nil || rel == "." || !filepath.IsLocal(rel) {
		return "", outside
	}
	// The backend gives a new file the default permissions of its folder (v5.10.0);
	// an attachment stays readable by its owner only, as before v5.10.0. A no-op on Windows.
	if err := os.Chmod(real, 0o600); err != nil {
		return "", fmt.Errorf("cannot restrict the permissions of %q: %w", name, err)
	}
	return path, nil
}
