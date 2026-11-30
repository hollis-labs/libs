package delivery

import (
	"os"
	"path/filepath"
	"strings"
)

// anchorPath expands a leading "~" and joins a relative path onto base. An
// empty base leaves a relative path relative to the working directory.
func anchorPath(base, p string) string {
	p = expandHome(p)
	if p == "" || filepath.IsAbs(p) || base == "" {
		return p
	}
	return filepath.Join(base, p)
}

func expandHome(path string) string {
	if path == "" || path[0] != '~' {
		return path
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return path
	}
	if path == "~" {
		return home
	}
	return filepath.Join(home, strings.TrimPrefix(path, "~/"))
}

func expandConfigValue(v string) string {
	return os.ExpandEnv(strings.TrimSpace(v))
}

// resolveCommand checks a command exists: a path is stat'ed, a bare name is
// looked up on PATH. It returns the resolved command, or a probe message.
func resolveCommand(command string) (string, string, bool) {
	if strings.ContainsRune(command, filepath.Separator) {
		if _, err := os.Stat(command); err != nil {
			return "", "command_missing:" + command, false
		}
		return command, "", true
	}
	path, err := lookPath(command)
	if err != nil {
		return "", "command_not_found:" + command, false
	}
	return path, "", true
}
