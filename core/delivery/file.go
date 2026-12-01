package delivery

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Built-in destination kinds.
const (
	KindFile     = "file"
	KindAPI      = "api"
	KindCLI      = "cli"
	KindCallback = "callback"
)

// FileConfig is the config of a "file" destination.
//
// The payload body is written to Root/<PathTemplate>/<FileName>.
// PathTemplate tokens: {subject_id}, {revision}, {<key>} for a metadata value
// as one sanitized path segment, and {path:<key>} for a metadata value as a
// relative path. An empty PathTemplate means "{subject_id}". An empty
// FileName is "payload" plus an extension for the media type.
type FileConfig struct {
	Root         string      `json:"root"`
	PathTemplate string      `json:"path_template,omitempty"`
	FileName     string      `json:"file_name,omitempty"`
	Retry        RetryPolicy `json:"retry"`
}

// FileExecutor writes payloads under a root directory. BaseDir anchors a
// relative Root; empty means the working directory.
type FileExecutor struct {
	BaseDir string
}

// DefaultRetry is a single attempt.
func (FileExecutor) DefaultRetry() RetryPolicy { return RetryPolicy{MaxAttempts: 1} }

func (e FileExecutor) root(destination Destination, cfg FileConfig) (string, error) {
	root := anchorPath(e.BaseDir, strings.TrimSpace(cfg.Root))
	if strings.TrimSpace(root) == "" {
		return "", fmt.Errorf("file destination %q missing root", destination.Name)
	}
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return "", fmt.Errorf("resolve destination root: %w", err)
	}
	return rootAbs, nil
}

// Execute writes the payload body and returns the written file's path.
func (e FileExecutor) Execute(_ context.Context, destination Destination, payload Payload) (string, error) {
	cfg, err := DecodeConfig[FileConfig](destination)
	if err != nil {
		return "", err
	}
	rootAbs, err := e.root(destination, cfg)
	if err != nil {
		return "", err
	}
	rel := resolveFilePath(cfg.PathTemplate, payload)
	if rel == "" {
		return "", fmt.Errorf("file destination %q: empty target path", destination.Name)
	}
	targetAbs, err := filepath.Abs(filepath.Join(rootAbs, rel))
	if err != nil {
		return "", fmt.Errorf("resolve target path: %w", err)
	}
	prefix := rootAbs + string(filepath.Separator)
	if targetAbs != rootAbs && !strings.HasPrefix(targetAbs, prefix) {
		return "", fmt.Errorf("destination path escapes root")
	}
	name := strings.TrimSpace(cfg.FileName)
	if name == "" {
		name = "payload" + extensionFor(payload.MediaType)
	}
	if name != filepath.Base(name) || name == "." || name == ".." {
		return "", fmt.Errorf("file destination %q: file_name must be a single path segment", destination.Name)
	}
	// The lexical check above does not see symlinks: a symlinked directory under
	// the root could lead outside it. Resolve the deepest existing part of the
	// target before creating anything, and the whole target after.
	if err := os.MkdirAll(rootAbs, 0o750); err != nil {
		return "", fmt.Errorf("mkdir destination root: %w", err)
	}
	realRoot, err := filepath.EvalSymlinks(rootAbs)
	if err != nil {
		return "", fmt.Errorf("resolve destination root: %w", err)
	}
	if err := withinRoot(realRoot, existingPrefix(targetAbs)); err != nil {
		return "", err
	}
	if err := os.MkdirAll(targetAbs, 0o750); err != nil {
		return "", fmt.Errorf("mkdir destination dir: %w", err)
	}
	if err := withinRoot(realRoot, targetAbs); err != nil {
		return "", err
	}
	path := filepath.Join(targetAbs, name)
	if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("file destination %q: target file is a symlink", destination.Name)
	}
	if err := os.WriteFile(path, payload.Body, 0o600); err != nil {
		return "", fmt.Errorf("write destination file: %w", err)
	}
	return path, nil
}

// existingPrefix is the longest leading part of p that exists.
func existingPrefix(p string) string {
	for {
		if _, err := os.Lstat(p); err == nil {
			return p
		}
		parent := filepath.Dir(p)
		if parent == p {
			return p
		}
		p = parent
	}
}

// withinRoot checks that p, with its symlinks resolved, is realRoot or under it.
func withinRoot(realRoot, p string) error {
	real, err := filepath.EvalSymlinks(p)
	if err != nil {
		return fmt.Errorf("resolve target path: %w", err)
	}
	if real != realRoot && !strings.HasPrefix(real, realRoot+string(filepath.Separator)) {
		return fmt.Errorf("destination path escapes root")
	}
	return nil
}

// Probe reports whether the root's parent directory exists.
func (e FileExecutor) Probe(_ context.Context, destination Destination) (ProbeResult, error) {
	cfg, err := DecodeConfig[FileConfig](destination)
	if err != nil {
		return ProbeResult{}, err
	}
	rootAbs, err := e.root(destination, cfg)
	if err != nil {
		return ProbeResult{}, err
	}
	parent := filepath.Dir(rootAbs)
	info, err := os.Stat(parent)
	if err != nil {
		return ProbeResult{Reachable: false, Message: "parent_missing:" + parent}, nil
	}
	if !info.IsDir() {
		return ProbeResult{Reachable: false, Message: "parent_not_dir:" + parent}, nil
	}
	return ProbeResult{Reachable: true, Message: "filesystem_ready:" + rootAbs}, nil
}

var pathToken = regexp.MustCompile(`\{(path:)?([A-Za-z0-9_.\-]+)\}`)

func resolveFilePath(tmpl string, payload Payload) string {
	tmpl = strings.TrimSpace(tmpl)
	if tmpl == "" {
		tmpl = "{subject_id}"
	}
	rel := pathToken.ReplaceAllStringFunc(tmpl, func(tok string) string {
		m := pathToken.FindStringSubmatch(tok)
		asPath, key := m[1] != "", m[2]
		var value string
		switch {
		case !asPath && key == "subject_id":
			value = payload.Subject.ID
		case !asPath && key == "revision":
			value = payload.Subject.Revision
		default:
			value = payload.Metadata[key]
		}
		if asPath {
			return sanitizeRelativePath(value)
		}
		return sanitizePathSegment(value)
	})
	return sanitizeRelativePath(rel)
}

var mediaTypeExtensions = map[string]string{
	"text/markdown":    ".md",
	"text/plain":       ".txt",
	"text/html":        ".html",
	"application/json": ".json",
}

func extensionFor(mediaType string) string {
	mt := strings.ToLower(strings.TrimSpace(mediaType))
	if i := strings.IndexByte(mt, ';'); i >= 0 {
		mt = strings.TrimSpace(mt[:i])
	}
	if ext, ok := mediaTypeExtensions[mt]; ok {
		return ext
	}
	return ".bin"
}

func sanitizePathSegment(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	value = strings.ToLower(value)
	var b strings.Builder
	lastDash := false
	for _, r := range value {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			lastDash = false
		case r == '.', r == '_', r == '-':
			b.WriteRune(r)
			lastDash = false
		default:
			if !lastDash {
				b.WriteRune('-')
				lastDash = true
			}
		}
	}
	value = strings.Trim(b.String(), "-._")
	value = collapseRepeated(value, "--", "-")
	value = collapseRepeated(value, "__", "_")
	value = collapseRepeated(value, "..", ".")
	if len(value) > 96 {
		value = strings.Trim(value[:96], "-._")
	}
	if value == "" {
		return "item"
	}
	return value
}

func sanitizeRelativePath(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	return strings.TrimPrefix(filepath.Clean(filepath.FromSlash(value)), string(filepath.Separator))
}

func collapseRepeated(value, needle, replacement string) string {
	for strings.Contains(value, needle) {
		value = strings.ReplaceAll(value, needle, replacement)
	}
	return value
}
