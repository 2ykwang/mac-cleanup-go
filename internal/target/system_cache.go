package target

import (
	"path/filepath"
	"strings"

	"github.com/2ykwang/mac-cleanup-go/internal/logger"
	"github.com/2ykwang/mac-cleanup-go/internal/types"
	"github.com/2ykwang/mac-cleanup-go/internal/utils"
)

// SystemCacheTarget scans system cache excluding paths defined in other categories
type SystemCacheTarget struct {
	*PathTarget
	excludePaths []string
	// brewCachePath is set by the registry; the homebrew target cleans that directory.
	brewCachePath func() string
}

var getLockedPaths = utils.GetLockedPaths

func NewSystemCacheTarget(cat types.Category, allCategories []types.Category) *SystemCacheTarget {
	var excludes []string
	for _, other := range allCategories {
		if other.ID == cat.ID {
			continue
		}
		for _, p := range other.Paths {
			expanded := utils.ExpandPath(p)
			// Remove trailing patterns for prefix matching
			expanded = strings.TrimSuffix(expanded, "/**")
			expanded = strings.TrimSuffix(expanded, "/*")
			expanded = strings.TrimSuffix(expanded, "*")
			// Ensure path ends with / for proper prefix matching
			if !strings.HasSuffix(expanded, "/") {
				expanded = expanded + "/"
			}
			excludes = append(excludes, expanded)
		}
	}

	return &SystemCacheTarget{
		PathTarget:   NewPathTarget(cat),
		excludePaths: excludes,
	}
}

func (s *SystemCacheTarget) Scan() (*types.ScanResult, error) {
	result := types.NewScanResult(s.category)

	if !s.IsAvailable() {
		return result, nil
	}

	paths := s.collectFilteredPaths()
	if len(paths) == 0 {
		return result, nil
	}
	result.Items, result.TotalSize, result.TotalFileCount = s.scanPathsParallel(paths)
	s.markLockedItems(result)
	return result, nil
}

// collectFilteredPaths gathers paths excluding those defined in other categories
func (s *SystemCacheTarget) collectFilteredPaths() []string {
	var brewCache string
	if s.brewCachePath != nil {
		brewCache = s.brewCachePath()
	}
	var paths []string
	for _, pattern := range s.category.Paths {
		matched, err := utils.GlobPaths(pattern)
		if err != nil {
			continue
		}
		for _, p := range matched {
			if isIgnoredName(filepath.Base(p)) {
				continue
			}
			if p != brewCache && !s.isExcluded(p) {
				paths = append(paths, p)
			}
		}
	}
	return paths
}

func (s *SystemCacheTarget) isExcluded(path string) bool {
	// Normalize path to end with / for consistent matching
	pathWithSlash := path
	if !strings.HasSuffix(pathWithSlash, "/") {
		pathWithSlash = path + "/"
	}

	for _, exclude := range s.excludePaths {
		// Check if path is the exclude dir itself, a child of it or a parent that holds it
		if strings.HasPrefix(pathWithSlash, exclude) || strings.HasPrefix(exclude, pathWithSlash) {
			return true
		}
	}
	return false
}

func (s *SystemCacheTarget) markLockedItems(result *types.ScanResult) {
	if len(result.Items) == 0 {
		return
	}

	basePath := ""
	for _, pattern := range s.category.Paths {
		basePath = utils.StripGlobPattern(pattern)
		if basePath != "" {
			break
		}
	}
	if basePath == "" {
		return
	}

	lockedPaths, err := getLockedPaths(basePath)
	if err != nil {
		logger.Warn("system cache lock check failed", "error", err)
		return
	}

	for i := range result.Items {
		if lockedPaths[result.Items[i].Path] {
			result.Items[i].Status = types.ItemStatusProcessLocked
		}
	}
}
