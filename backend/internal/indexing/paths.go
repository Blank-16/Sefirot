package indexing

import (
	"errors"
	"fmt"
	"os"
	"path"
	"strings"
)

func hasControlChar(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

func isWindowsReservedName(part string) bool {
	base := part
	if dot := strings.IndexByte(part, '.'); dot >= 0 {
		base = part[:dot]
	}
	base = strings.ToUpper(strings.TrimRight(base, " "))
	switch base {
	case "CON", "PRN", "AUX", "NUL",
		"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		return true
	}
	return false
}

func SafeRelativePath(raw string) (string, error) {
	if hasControlChar(raw) {
		return "", fmt.Errorf("invalid vault path")
	}
	raw = strings.TrimSpace(strings.ReplaceAll(raw, `\`, "/"))
	if raw == "" || strings.HasPrefix(raw, "/") || strings.Contains(raw, ":") {
		return "", fmt.Errorf("invalid vault path")
	}
	clean := path.Clean(raw)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("path escapes vault")
	}
	for _, part := range strings.Split(clean, "/") {
		if part == ".." || part == "" || strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") || isWindowsReservedName(part) {
			return "", fmt.Errorf("invalid path segment")
		}
	}
	if IsReserved(clean) {
		return "", fmt.Errorf("path is reserved for application data")
	}
	return clean, nil
}

func EnsureRootDirs(root *os.Root, rel string) error {
	dir := path.Dir(rel)
	if dir == "." {
		return nil
	}
	current := ""
	for _, part := range strings.Split(dir, "/") {
		current = path.Join(current, part)
		if err := root.Mkdir(current, 0755); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
	}
	return nil
}

// ReservedDir holds application state (staging files, trash) inside the vault.
// It is never indexed, listed, exported, or served.
const ReservedDir = ".sefirot"

var reservedDirs = map[string]bool{
	ReservedDir:    true,
	".git":         true,
	".obsidian":    true,
	".trash":       true,
	"node_modules": true,
}

func IsReserved(rel string) bool {
	normalized := strings.ReplaceAll(rel, `\`, "/")
	for _, part := range strings.Split(normalized, "/") {
		if reservedDirs[strings.ToLower(part)] {
			return true
		}
	}
	return false
}
