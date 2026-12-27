package utils

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/2ykwang/mac-cleanup-go/internal/logger"
)

var (
	osUserHomeDir = os.UserHomeDir
	osReadDir     = os.ReadDir
	execCommand   = exec.Command
	execLookPath  = exec.LookPath
)

const defaultWorkersMax = 16

func DefaultWorkers() int {
	workers := runtime.GOMAXPROCS(0)
	if workers < 1 {
		return 1
	}
	if workers > defaultWorkersMax {
		return defaultWorkersMax
	}
	return workers
}

// darwinUserCacheDirPrefix stands for the per-user cache root reported by
// `getconf DARWIN_USER_CACHE_DIR` (/var/folders/<a>/<b>/C).
const darwinUserCacheDirPrefix = "$DARWIN_USER_CACHE_DIR/"

// darwinUserCacheDir runs getconf once per process. On failure, paths that use
// the prefix stay unexpanded so their globs match nothing.
var darwinUserCacheDir = sync.OnceValues(lookupDarwinUserCacheDir)

func lookupDarwinUserCacheDir() (string, error) {
	out, err := execCommand("getconf", "DARWIN_USER_CACHE_DIR").Output()
	if err != nil {
		logger.Warn("darwin user cache dir lookup failed", "error", err)
		return "", fmt.Errorf("getconf DARWIN_USER_CACHE_DIR: %w", err)
	}
	dir := strings.TrimSpace(string(out))
	if !filepath.IsAbs(dir) {
		logger.Warn("darwin user cache dir lookup returned non-absolute path", "output", dir)
		return "", fmt.Errorf("getconf DARWIN_USER_CACHE_DIR: unexpected output %q", dir)
	}
	return dir, nil
}

func ExpandPath(path string) string {
	if strings.HasPrefix(path, "~/") {
		home, err := osUserHomeDir()
		if err != nil {
			return path
		}
		return filepath.Join(home, path[2:])
	}
	if strings.HasPrefix(path, darwinUserCacheDirPrefix) {
		dir, err := darwinUserCacheDir()
		if err != nil {
			return path
		}
		return filepath.Join(dir, path[len(darwinUserCacheDirPrefix):])
	}
	return path
}

func FormatSize(bytes int64) string {
	const (
		KB = 1024
		MB = KB * 1024
		GB = MB * 1024
		TB = GB * 1024
	)

	switch {
	case bytes >= TB:
		return fmt.Sprintf("%.1f TB", float64(bytes)/TB)
	case bytes >= GB:
		return fmt.Sprintf("%.1f GB", float64(bytes)/GB)
	case bytes >= MB:
		return fmt.Sprintf("%d MB", (bytes+MB/2)/MB)
	case bytes >= KB:
		return fmt.Sprintf("%d KB", (bytes+KB/2)/KB)
	default:
		return fmt.Sprintf("%d B", bytes)
	}
}

// FormatAge formats a time.Time as a human-readable age string
// Examples: "5m", "3h", "7d", "2mo", "1y"
func FormatAge(t time.Time) string {
	if t.IsZero() {
		return "-"
	}

	duration := time.Since(t)

	minutes := int(duration.Minutes())
	hours := int(duration.Hours())
	days := hours / 24
	months := days / 30
	years := days / 365

	switch {
	case hours < 1:
		if minutes < 1 {
			return "<1m"
		}
		return fmt.Sprintf("%dm", minutes)
	case hours < 24:
		return fmt.Sprintf("%dh", hours)
	case days < 30:
		return fmt.Sprintf("%dd", days)
	case months < 12:
		return fmt.Sprintf("%dmo", months)
	default:
		return fmt.Sprintf("%dy", years)
	}
}

func PathExists(path string) bool {
	expanded := ExpandPath(path)
	_, err := os.Stat(expanded)
	return err == nil
}

var CommandExists = func(cmd string) bool {
	_, err := execLookPath(cmd)
	return err == nil
}

// SizeOption configures GetDirSizeWithCount behavior.
type SizeOption func(*sizeOpts)

type sizeOpts struct {
	ignoreNames map[string]bool
	cutoff      time.Time
}

var ErrModifiedSince = errors.New("modified since cutoff")

// WithModifiedBefore makes GetDirStats fail with ErrModifiedSince once anything
// it dates is at or after cutoff, instead of measuring a tree the caller drops.
func WithModifiedBefore(cutoff time.Time) SizeOption {
	return func(o *sizeOpts) { o.cutoff = cutoff }
}

func (o sizeOpts) tooRecent(modified time.Time) bool {
	return !o.cutoff.IsZero() && !modified.Before(o.cutoff)
}

// WithIgnoreNames excludes files whose basename matches any of the given names
// from size and count totals.
func WithIgnoreNames(names ...string) SizeOption {
	return func(o *sizeOpts) {
		if o.ignoreNames == nil {
			o.ignoreNames = make(map[string]bool, len(names))
		}
		for _, n := range names {
			o.ignoreNames[n] = true
		}
	}
}

type DirStats struct {
	Size       int64
	FileCount  int64
	ModifiedAt time.Time
}

func (s *DirStats) updateNewest(modified time.Time) {
	if modified.After(s.ModifiedAt) {
		s.ModifiedAt = modified
	}
}

// GetDirStats returns the latest modification time of the root or any file below it.
// Ignored files contribute only their modification time.
func GetDirStats(path string, opts ...SizeOption) (DirStats, error) {
	return getDirStats(path, true, opts...)
}

func GetDirSizeWithCount(path string, opts ...SizeOption) (int64, int64, error) {
	stats, err := getDirStats(path, false, opts...)
	return stats.Size, stats.FileCount, err
}

func getDirStats(path string, collectNewest bool, opts ...SizeOption) (DirStats, error) {
	var cfg sizeOpts
	for _, opt := range opts {
		opt(&cfg)
	}

	info, err := os.Lstat(path)
	if err != nil {
		return DirStats{}, err
	}
	var stats DirStats
	if collectNewest {
		stats.ModifiedAt = info.ModTime()
	}
	if !info.IsDir() {
		if !collectNewest || !cfg.ignoreNames[info.Name()] {
			stats.Size, stats.FileCount = info.Size(), 1
		}
		return stats, nil
	}

	walk := &dirWalk{opts: cfg, newest: collectNewest, stats: stats}
	dirPoolFor(path).run(walk, path)
	if cfg.tooRecent(walk.stats.ModifiedAt) {
		return DirStats{}, ErrModifiedSince
	}
	return walk.stats, nil
}

func GetDirSize(path string) (int64, error) {
	size, _, err := GetDirSizeWithCount(path)
	return size, err
}

func GetFileSize(path string) (int64, error) {
	info, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	if info.IsDir() {
		return GetDirSize(path)
	}
	return info.Size(), nil
}

func GlobPaths(pattern string) ([]string, error) {
	expanded := ExpandPath(pattern)
	return filepath.Glob(expanded)
}

// CheckFullDiskAccess checks if the app has Full Disk Access permission
// by attempting to read the Trash directory
func CheckFullDiskAccess() bool {
	trashPath := ExpandPath("~/.Trash")
	_, err := osReadDir(trashPath)
	return err == nil
}

// StripGlobPattern removes glob patterns from a path to find an existing parent directory
func StripGlobPattern(path string) string {
	expanded := ExpandPath(path)

	// Try the path as-is first
	if _, err := os.Stat(expanded); err == nil {
		return expanded
	}

	// Strip trailing glob patterns and find existing parent
	for strings.ContainsAny(expanded, "*?[") {
		// Check for glob characters

		// Get parent directory
		parent := filepath.Dir(expanded)
		if parent == expanded {
			break
		}
		expanded = parent

		// Check if parent exists
		if _, err := os.Stat(expanded); err == nil {
			return expanded
		}
	}

	return expanded
}

// OpenInFinder opens the specified path in macOS Finder.
// For files, it opens the parent directory with the file selected (-R flag).
// For directories, it opens the directory directly.
func OpenInFinder(path string) error {
	expanded := ExpandPath(path)

	info, err := os.Stat(expanded)
	if err != nil {
		return err
	}

	if info.IsDir() {
		return execCommand("open", expanded).Run()
	}
	return execCommand("open", "-R", expanded).Run()
}
