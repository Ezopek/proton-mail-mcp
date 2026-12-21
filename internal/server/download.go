package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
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
//
// On Unix the backend gives a new file the default permissions of its folder
// (v5.10.0), so it writes into a private staging directory (0700) inside the
// download directory: nobody else can open the file there, whatever the umask
// is, even if the run is interrupted. The file is then set to 0600 and linked
// into the download directory under its name, or under "name (n).ext" when that
// name is taken; an existing file is never replaced. Windows has no such bits and
// the backend writes into the download directory itself.
func (b *backend) downloadOne(ctx context.Context, messageID string, a attachment) (string, error) {
	dest := b.cfg.DownloadDir
	if runtime.GOOS != "windows" {
		staging, err := os.MkdirTemp(dest, ".staging-")
		if err != nil {
			return "", fmt.Errorf("cannot create a private directory for the download: %w", err)
		}
		defer func() { _ = os.RemoveAll(staging) }() // best effort: it holds only what this call wrote
		dest = staging
	}
	argv, err := b.cmd.Download(messageID, a.ID, dest)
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
	if dest == b.cfg.DownloadDir {
		return b.insideDownloadDir(written.Name)
	}
	return b.publish(dest, written.Name)
}

// publish moves the file the backend wrote into the staging directory to the
// download directory, readable by its owner only.
func (b *backend) publish(staging, name string) (string, error) {
	outside := fmt.Errorf("proton named the file %q, which is not a plain file name; it was not returned", name)
	if name == "." || name == ".." || name != filepath.Base(name) || !filepath.IsLocal(name) {
		return "", outside
	}
	from := filepath.Join(staging, name)
	if fi, err := os.Lstat(from); err != nil {
		return "", fmt.Errorf("proton named the file %q, but it was not written: %w", name, err)
	} else if !fi.Mode().IsRegular() {
		return "", outside
	}
	if err := os.Chmod(from, 0o600); err != nil {
		return "", fmt.Errorf("cannot restrict the permissions of %q: %w", name, err)
	}
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for n := 0; n < 1000; n++ {
		final := name
		if n > 0 {
			final = fmt.Sprintf("%s (%d)%s", stem, n, ext)
		}
		err := os.Link(from, filepath.Join(b.cfg.DownloadDir, final))
		if err == nil {
			return filepath.Join(b.cfg.DownloadDir, final), nil
		}
		if !errors.Is(err, os.ErrExist) {
			return "", fmt.Errorf("cannot place %q in the download directory: %w", name, err)
		}
	}
	return "", fmt.Errorf("cannot place %q in the download directory: too many files of that name", name)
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
	return path, nil
}
