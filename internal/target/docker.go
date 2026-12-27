package target

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/2ykwang/mac-cleanup-go/internal/logger"
	"github.com/2ykwang/mac-cleanup-go/internal/types"
	"github.com/2ykwang/mac-cleanup-go/internal/utils"
)

type DockerTarget struct {
	category    types.Category
	volumesOnly bool
}

const (
	dockerShortIDLength = 12
	dockerNameLimit     = 50

	dockerPathPrefixImage  = "docker:image:"
	dockerPathPrefixVolume = "docker:volume:"
	dockerPathBuildCache   = "docker:build-cache"
)

func NewDockerTarget(cat types.Category) *DockerTarget {
	return &DockerTarget{category: cat}
}

func NewDockerVolumesTarget(cat types.Category) *DockerTarget {
	return &DockerTarget{category: cat, volumesOnly: true}
}

func (s *DockerTarget) Category() types.Category {
	return s.category
}

// dockerVersionTimeout bounds the `docker version` probe: a scan ends only after
// every target answers, so a hung Docker daemon must not block indefinitely.
// A var so tests can shorten it.
var dockerVersionTimeout = 3 * time.Second

// dockerUsageTimeout bounds `docker system df`, which walks every image and
// volume and so can take minutes on a large installation.
var dockerUsageTimeout = 2 * time.Minute

func (s *DockerTarget) IsAvailable() bool {
	if !utils.CommandExists("docker") {
		logger.Debug("docker command not found")
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), dockerVersionTimeout)
	defer cancel()
	if err := execCommandContext(ctx, "docker", "version").Run(); err != nil {
		logger.Warn("docker not available", "error", err)
		return false
	}
	return true
}

type dockerDfOutput struct {
	Type        string `json:"Type"`
	TotalCount  string `json:"TotalCount"`
	Active      string `json:"Active"`
	Size        string `json:"Size"`
	Reclaimable string `json:"Reclaimable"`
}

type dockerDfVerbose struct {
	Images     []dockerDfImage     `json:"Images"`
	Containers []dockerDfContainer `json:"Containers"`
	Volumes    []dockerDfVolume    `json:"Volumes"`
}

type dockerImageAggregate struct {
	ID   string
	Size int64
	Tags map[string]struct{}
}

type containerUsage struct {
	imageUsedBy  map[string]map[string]struct{}
	volumeUsedBy map[string]map[string]struct{}
}

type dockerDfImage struct {
	ID         string `json:"ID"`
	Repository string `json:"Repository"`
	Tag        string `json:"Tag"`
	Size       string `json:"Size"`
	UniqueSize string `json:"UniqueSize"`
}

type dockerDfContainer struct {
	Image  string `json:"Image"`
	Names  string `json:"Names"`
	Mounts string `json:"Mounts"`
}

type dockerDfVolume struct {
	Name string `json:"Name"`
	Size string `json:"Size"`
}

func (s *DockerTarget) Scan() (*types.ScanResult, error) {
	result := types.NewScanResult(s.category)

	if !s.IsAvailable() {
		return result, nil
	}

	verbose, err := s.fetchVerboseDf()
	if err != nil {
		result.Error = err
		return result, nil
	}

	usage := buildContainerUsage(verbose)
	if s.volumesOnly {
		appendVolumeItems(result, verbose.Volumes, usage.volumeUsedBy)
	} else {
		appendImageItems(result, verbose.Images, usage.imageUsedBy)
		s.appendBuildCache(result)
	}

	logger.Info("docker scan completed",
		"resourceTypes", len(result.Items),
		"totalSize", result.TotalSize)

	return result, nil
}

func buildContainerUsage(verbose *dockerDfVerbose) containerUsage {
	volumeSet := make(map[string]struct{}, len(verbose.Volumes))
	for _, v := range verbose.Volumes {
		if v.Name != "" {
			volumeSet[v.Name] = struct{}{}
		}
	}

	usage := containerUsage{
		imageUsedBy:  make(map[string]map[string]struct{}),
		volumeUsedBy: make(map[string]map[string]struct{}),
	}

	for _, c := range verbose.Containers {
		name := strings.TrimPrefix(strings.TrimSpace(c.Names), "/")
		if name == "" {
			continue
		}
		imageRef := strings.TrimSpace(c.Image)
		if imageRef != "" {
			addUsedBy(usage.imageUsedBy, imageRef, name)
			if !dockerHasTag(imageRef) {
				addUsedBy(usage.imageUsedBy, imageRef+":latest", name)
			}
		}
		if c.Mounts != "" {
			for _, mount := range strings.Split(c.Mounts, ",") {
				mount = strings.TrimSpace(mount)
				if mount == "" {
					continue
				}
				if _, ok := volumeSet[mount]; ok {
					addUsedBy(usage.volumeUsedBy, mount, name)
				}
			}
		}
	}

	return usage
}

func aggregateImages(images []dockerDfImage) map[string]*dockerImageAggregate {
	aggregates := make(map[string]*dockerImageAggregate, len(images))
	for _, img := range images {
		if img.ID == "" {
			continue
		}

		var size int64
		if img.UniqueSize != "" {
			size = parseDockerSize(img.UniqueSize)
		} else {
			size = parseDockerSize(img.Size)
		}

		if size == 0 {
			continue
		}

		agg := aggregates[img.ID]
		if agg == nil {
			agg = &dockerImageAggregate{
				ID:   img.ID,
				Size: size,
				Tags: make(map[string]struct{}),
			}
			aggregates[img.ID] = agg
		} else if size > agg.Size {
			agg.Size = size
		}

		repo := strings.TrimSpace(img.Repository)
		tag := strings.TrimSpace(img.Tag)
		if repo != "" && repo != "<none>" && tag != "" && tag != "<none>" {
			agg.Tags[repo+":"+tag] = struct{}{}
		}
	}
	return aggregates
}

func appendImageItems(result *types.ScanResult, images []dockerDfImage, imageUsedBy map[string]map[string]struct{}) {
	imageAggregates := aggregateImages(images)

	imageIDs := make([]string, 0, len(imageAggregates))
	for id := range imageAggregates {
		imageIDs = append(imageIDs, id)
	}
	sort.Strings(imageIDs)

	for _, imageID := range imageIDs {
		agg := imageAggregates[imageID]
		tags := make([]string, 0, len(agg.Tags))
		for tag := range agg.Tags {
			tags = append(tags, tag)
		}
		sort.Strings(tags)

		var label string
		if len(tags) > 0 {
			label = tags[0]
		} else {
			shortID := strings.TrimPrefix(imageID, "sha256:")
			if shortID == "" {
				shortID = "unknown"
			}
			if len(shortID) > dockerShortIDLength {
				shortID = shortID[:dockerShortIDLength]
			}
			label = "untagged@" + shortID
		}

		baseName := "Image: " + truncateName(label, dockerNameLimit)
		if len(tags) > 1 {
			baseName = fmt.Sprintf("%s (+%d tags)", baseName, len(tags)-1)
		}

		combined := make(map[string]struct{})
		for _, key := range []string{imageID, strings.TrimPrefix(imageID, "sha256:")} {
			for name := range imageUsedBy[key] {
				combined[name] = struct{}{}
			}
		}
		for _, tag := range tags {
			for name := range imageUsedBy[tag] {
				combined[name] = struct{}{}
			}
		}
		usedBy := usedByList(combined)
		displayName := appendUsedBy(baseName, usedBy)

		appendDockerItem(result, dockerPathPrefixImage+imageID, agg.Size, baseName, displayName, usedBy)
	}
}

func appendVolumeItems(result *types.ScanResult, volumes []dockerDfVolume, volumeUsedBy map[string]map[string]struct{}) {
	for _, v := range volumes {
		if v.Name == "" {
			continue
		}
		size := parseDockerSize(v.Size)
		if size == 0 {
			continue
		}
		baseName := "Volume: " + truncateName(v.Name, dockerNameLimit)
		usedBy := usedByList(volumeUsedBy[v.Name])
		displayName := appendUsedBy(baseName, usedBy)

		appendDockerItem(result, dockerPathPrefixVolume+v.Name, size, baseName, displayName, usedBy)
	}
}

func (s *DockerTarget) appendBuildCache(result *types.ScanResult) {
	buildCacheSize := s.fetchBuildCacheSize()
	if buildCacheSize > 0 {
		name := "Docker Build Cache"
		appendDockerItem(result, dockerPathBuildCache, buildCacheSize, name, name, nil)
	}
}

func (s *DockerTarget) Clean(items []types.CleanableItem) (*types.CleanResult, error) {
	result := types.NewCleanResult(s.category)

	for _, item := range items {
		cmd, err := s.cleanCommand(item.Path)
		if err != nil {
			result.Errors = append(result.Errors, err.Error())
			continue
		}
		if err := cmd.Run(); err != nil {
			logger.Warn("docker prune failed", "resourceType", item.Path, "error", err)
			result.Errors = append(result.Errors, fmt.Sprintf("%s: %v", item.Path, err))
		} else {
			logger.Debug("docker prune succeeded", "resourceType", item.Path, "size", item.Size)
			result.FreedSpace += item.Size
			result.CleanedItems++
		}
	}

	logger.Info("docker clean completed",
		"cleanedItems", result.CleanedItems,
		"freedSpace", result.FreedSpace,
		"errors", len(result.Errors))

	return result, nil
}

func (s *DockerTarget) cleanCommand(path string) (*exec.Cmd, error) {
	switch {
	case s.volumesOnly && strings.HasPrefix(path, dockerPathPrefixVolume):
		if name := strings.TrimPrefix(path, dockerPathPrefixVolume); name != "" {
			return execCommand("docker", "volume", "rm", name), nil
		}
	case !s.volumesOnly && strings.HasPrefix(path, dockerPathPrefixImage):
		if id := strings.TrimPrefix(path, dockerPathPrefixImage); id != "" {
			return execCommand("docker", "image", "rm", id), nil
		}
	case !s.volumesOnly && path == dockerPathBuildCache:
		return execCommand("docker", "builder", "prune", "-af"), nil
	}
	return nil, fmt.Errorf("%s: unsupported item for %s", path, s.category.ID)
}

func (s *DockerTarget) fetchVerboseDf() (*dockerDfVerbose, error) {
	ctx, cancel := context.WithTimeout(context.Background(), dockerUsageTimeout)
	defer cancel()
	output, err := execCommandContext(ctx, "docker", "system", "df", "-v", "--format", "{{json .}}").Output()
	if err != nil {
		if ctx.Err() != nil {
			err = fmt.Errorf("docker system df didn't finish within %s", dockerUsageTimeout)
		}
		logger.Warn("docker system df -v failed", "error", err)
		return nil, err
	}

	line := strings.TrimSpace(string(output))
	if line == "" {
		return &dockerDfVerbose{}, nil
	}

	var df dockerDfVerbose
	if err := json.Unmarshal([]byte(line), &df); err != nil {
		logger.Warn("docker df -v json parse failed", "error", err)
		return nil, err
	}
	return &df, nil
}

func (s *DockerTarget) fetchBuildCacheSize() int64 {
	ctx, cancel := context.WithTimeout(context.Background(), dockerUsageTimeout)
	defer cancel()
	output, err := execCommandContext(ctx, "docker", "system", "df", "--format", "{{json .}}").Output()
	if err != nil {
		logger.Warn("docker system df failed", "error", err)
		return 0
	}

	lines := strings.Split(strings.TrimSpace(string(output)), "\n")
	for _, line := range lines {
		if line == "" {
			continue
		}
		var df dockerDfOutput
		if err := json.Unmarshal([]byte(line), &df); err != nil {
			continue
		}
		if strings.EqualFold(df.Type, "Build Cache") {
			return parseDockerSize(df.Reclaimable)
		}
	}
	return 0
}

func addUsedBy(store map[string]map[string]struct{}, key, name string) {
	if key == "" || name == "" {
		return
	}
	if _, ok := store[key]; !ok {
		store[key] = make(map[string]struct{})
	}
	store[key][name] = struct{}{}
}

func usedByList(set map[string]struct{}) []string {
	if len(set) == 0 {
		return nil
	}
	names := make([]string, 0, len(set))
	for name := range set {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func appendDockerItem(result *types.ScanResult, path string, size int64, name, displayName string, usedBy []string) {
	item := types.CleanableItem{
		Path:        path,
		Size:        size,
		FileCount:   1,
		Name:        name,
		DisplayName: displayName,
		IsDirectory: false,
	}
	if len(usedBy) > 0 {
		item.Status = types.ItemStatusProcessLocked
	}
	result.Items = append(result.Items, item)
	result.TotalSize += size
	result.TotalFileCount++
}

func appendUsedBy(name string, usedBy []string) string {
	if len(usedBy) == 0 {
		return name
	}
	first := usedBy[0]
	extra := len(usedBy) - 1
	if extra > 0 {
		return fmt.Sprintf("%s [Used By: %s (+%d)]", name, first, extra)
	}
	return fmt.Sprintf("%s [Used By: %s]", name, first)
}

func dockerHasTag(ref string) bool {
	if ref == "" {
		return false
	}
	if strings.Contains(ref, "@") {
		return true
	}
	lastSlash := strings.LastIndex(ref, "/")
	lastColon := strings.LastIndex(ref, ":")
	return lastColon > lastSlash
}

func truncateName(name string, limit int) string {
	if limit <= 0 {
		return name
	}
	runes := []rune(name)
	if len(runes) <= limit {
		return name
	}
	return string(runes[:limit])
}

func parseDockerSize(s string) int64 {
	if idx := strings.Index(s, "("); idx != -1 {
		s = strings.TrimSpace(s[:idx])
	}

	s = strings.ToUpper(strings.TrimSpace(s))
	if s == "0B" || s == "" {
		return 0
	}

	var multiplier int64 = 1
	switch {
	case strings.HasSuffix(s, "KB"):
		multiplier = 1024
		s = strings.TrimSuffix(s, "KB")
	case strings.HasSuffix(s, "MB"):
		multiplier = 1024 * 1024
		s = strings.TrimSuffix(s, "MB")
	case strings.HasSuffix(s, "GB"):
		multiplier = 1024 * 1024 * 1024
		s = strings.TrimSuffix(s, "GB")
	case strings.HasSuffix(s, "TB"):
		multiplier = 1024 * 1024 * 1024 * 1024
		s = strings.TrimSuffix(s, "TB")
	case strings.HasSuffix(s, "B"):
		s = strings.TrimSuffix(s, "B")
	}

	value, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return 0
	}
	return int64(value * float64(multiplier))
}
