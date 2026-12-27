package target

import (
	"context"
	"math"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/2ykwang/mac-cleanup-go/internal/types"
	"github.com/2ykwang/mac-cleanup-go/internal/utils"
)

func TestNewDockerTarget_ReturnsNonNil(t *testing.T) {
	cat := types.Category{ID: "docker", Name: "Docker"}

	s := NewDockerTarget(cat)

	assert.NotNil(t, s)
}

func TestDockerTarget_Category_ReturnsConfiguredCategory(t *testing.T) {
	cat := types.Category{
		ID:     "docker",
		Name:   "Docker",
		Safety: types.SafetyLevelModerate,
	}

	s := NewDockerTarget(cat)
	result := s.Category()

	assert.Equal(t, "docker", result.ID)
	assert.Equal(t, "Docker", result.Name)
}

func TestDockerTarget_Scan_ExcludesUnusedNamedDatabaseVolume(t *testing.T) {
	verbose := `{"Images":[{"ID":"sha256:img1","Repository":"postgres","Tag":"latest","Size":"1GB"}],"Containers":[],"Volumes":[{"Name":"postgres-data","Size":"2GB"}]}`
	defer stubDockerScan(t, verbose, `{"Type":"Build Cache","Reclaimable":"1GB"}`)()
	s := NewDockerTarget(types.Category{ID: "docker"})

	result, err := s.Scan()

	require.NoError(t, err)
	require.NoError(t, result.Error)
	require.Len(t, result.Items, 2)
	assert.Equal(t, dockerPathPrefixImage+"sha256:img1", result.Items[0].Path)
	assert.Equal(t, dockerPathBuildCache, result.Items[1].Path)
}

func TestDockerTarget_Clean_RejectsVolumeInput(t *testing.T) {
	original := execCommand
	defer func() { execCommand = original }()
	var calls [][]string
	execCommand = func(name string, args ...string) *exec.Cmd {
		calls = append(calls, append([]string{name}, args...))
		return exec.Command("true")
	}
	s := NewDockerTarget(types.Category{ID: "docker"})

	result, err := s.Clean([]types.CleanableItem{{Path: dockerPathPrefixVolume + "postgres-data", Size: 100}})

	require.NoError(t, err)
	assert.Empty(t, calls)
	require.Len(t, result.Errors, 1)
	assert.Contains(t, result.Errors[0], "docker:volume:postgres-data")
	assert.Contains(t, result.Errors[0], "docker")
	assert.Zero(t, result.CleanedItems)
}

func TestParseDockerSize_KBWithPercentage(t *testing.T) {
	result := parseDockerSize("53.25kB (100%)")

	kb := float64(1024)
	expected := int64(53.25 * kb)
	assertWithinMargin(t, "53.25kB (100%)", result, expected, 0.01)
}

func TestParseDockerSize_GBWithPercentage(t *testing.T) {
	result := parseDockerSize("2.371GB (93%)")

	gb := float64(1024 * 1024 * 1024)
	expected := int64(2.371 * gb)
	assertWithinMargin(t, "2.371GB (93%)", result, expected, 0.01)
}

func TestParseDockerSize_ZeroBytes(t *testing.T) {
	result := parseDockerSize("0B")

	assert.Equal(t, int64(0), result)
}

func TestParseDockerSize_EmptyString(t *testing.T) {
	result := parseDockerSize("")

	assert.Equal(t, int64(0), result)
}

func TestParseDockerSize_Bytes(t *testing.T) {
	assert.Equal(t, int64(100), parseDockerSize("100B"))
}

func TestParseDockerSize_KB(t *testing.T) {
	assert.Equal(t, int64(1024), parseDockerSize("1KB"))
}

func TestParseDockerSize_MB(t *testing.T) {
	assert.Equal(t, int64(1024*1024), parseDockerSize("1MB"))
}

func TestParseDockerSize_GB(t *testing.T) {
	assert.Equal(t, int64(1024*1024*1024), parseDockerSize("1GB"))
}

func TestParseDockerSize_TB(t *testing.T) {
	assert.Equal(t, int64(1024*1024*1024*1024), parseDockerSize("1TB"))
}

func TestParseDockerSize_CaseInsensitive(t *testing.T) {
	expected := int64(1024 * 1024 * 1024)

	assert.Equal(t, expected, parseDockerSize("1gb"))
	assert.Equal(t, expected, parseDockerSize("1GB"))
	assert.Equal(t, expected, parseDockerSize("1Gb"))
}

func TestParseDockerSize_WithWhitespace(t *testing.T) {
	expected := int64(1024 * 1024 * 1024)

	assert.Equal(t, expected, parseDockerSize("  1GB  "))
	assert.Equal(t, expected, parseDockerSize("1GB "))
	assert.Equal(t, expected, parseDockerSize(" 1GB"))
}

func TestDockerHasTag(t *testing.T) {
	assert.False(t, dockerHasTag(""))
	assert.True(t, dockerHasTag("repo@sha256:abc"))
	assert.False(t, dockerHasTag("localhost:5000/repo"))
	assert.True(t, dockerHasTag("localhost:5000/repo:latest"))
	assert.True(t, dockerHasTag("repo:tag"))
}

func TestDockerTarget_Clean_IncludesCategoryInResult(t *testing.T) {
	cat := types.Category{ID: "docker", Name: "Docker"}
	s := NewDockerTarget(cat)

	result, err := s.Clean(nil)

	assert.NoError(t, err)
	assert.Equal(t, "docker", result.Category.ID)
}

func TestDockerTarget_Scan_Integration(t *testing.T) {
	if os.Getenv("MAC_CLEANUP_DOCKER_INTEGRATION") != "1" {
		t.Skip("set MAC_CLEANUP_DOCKER_INTEGRATION=1 to run the Docker integration test")
	}

	cat := types.Category{
		ID:       "docker",
		Name:     "Docker",
		Method:   types.MethodBuiltin,
		CheckCmd: "docker",
	}

	s := NewDockerTarget(cat)
	if !s.IsAvailable() {
		t.Skip("Docker not available")
	}

	result, err := s.Scan()

	assert.NoError(t, err)
	assert.Equal(t, "docker", result.Category.ID)
	t.Logf("Found %d items, total size: %d bytes", len(result.Items), result.TotalSize)
}

func assertWithinMargin(t *testing.T, input string, result, expected int64, marginPercent float64) {
	t.Helper()

	if expected == 0 {
		assert.Equal(t, int64(0), result, "parseDockerSize(%q)", input)
		return
	}

	diff := math.Abs(float64(result-expected)) / float64(expected)
	assert.LessOrEqual(t, diff, marginPercent,
		"parseDockerSize(%q) = %d, expected ~%d (within %.0f%%)",
		input, result, expected, marginPercent*100)
}

type dockerExecFixture struct {
	commandExists bool
	versionOK     bool
	verboseOutput string
	verboseErr    bool
	summaryOutput string
	summaryErr    bool
}

func withDockerExecFixture(t *testing.T, fixture dockerExecFixture) func() {
	t.Helper()

	originalCommandExists := utils.CommandExists
	originalCmd := execCommand
	originalCtx := execCommandContext

	utils.CommandExists = func(_ string) bool {
		return fixture.commandExists
	}
	// build returns a canned command for the given docker args. Queries go through
	// execCommandContext and Clean uses execCommand, so both vars share it.
	build := func(args ...string) *exec.Cmd {
		if len(args) > 0 && args[0] == "version" {
			if fixture.versionOK {
				return exec.Command("true")
			}
			return exec.Command("false")
		}
		if len(args) >= 3 && args[0] == "system" && args[1] == "df" && args[2] == "-v" {
			if fixture.verboseErr {
				return exec.Command("false")
			}
			return exec.Command("echo", fixture.verboseOutput)
		}
		if len(args) >= 2 && args[0] == "system" && args[1] == "df" {
			if fixture.summaryErr {
				return exec.Command("false")
			}
			return exec.Command("echo", fixture.summaryOutput)
		}
		return exec.Command("true")
	}
	execCommand = func(_ string, args ...string) *exec.Cmd {
		return build(args...)
	}
	execCommandContext = func(_ context.Context, _ string, args ...string) *exec.Cmd {
		return build(args...)
	}

	return func() {
		utils.CommandExists = originalCommandExists
		execCommand = originalCmd
		execCommandContext = originalCtx
	}
}

func stubDockerScan(t *testing.T, verboseOutput, summaryOutput string) func() {
	t.Helper()
	return withDockerExecFixture(t, dockerExecFixture{
		commandExists: true,
		versionOK:     true,
		verboseOutput: verboseOutput,
		summaryOutput: summaryOutput,
	})
}

func TestIsAvailable_ReturnsFalse_WhenVersionTimesOut(t *testing.T) {
	originalExists := utils.CommandExists
	originalCtx := execCommandContext
	originalTimeout := dockerVersionTimeout
	defer func() {
		utils.CommandExists = originalExists
		execCommandContext = originalCtx
		dockerVersionTimeout = originalTimeout
	}()

	utils.CommandExists = func(_ string) bool { return true }
	dockerVersionTimeout = 50 * time.Millisecond
	execCommandContext = func(ctx context.Context, _ string, _ ...string) *exec.Cmd {
		return exec.CommandContext(ctx, "sleep", "5")
	}

	s := NewDockerTarget(types.Category{ID: "docker"})

	start := time.Now()
	available := s.IsAvailable()
	elapsed := time.Since(start)

	assert.False(t, available)
	assert.Less(t, elapsed, time.Second)
}

func TestDockerTarget_IsAvailable_ReturnsFalse_WhenDockerNotExists(t *testing.T) {
	defer withDockerExecFixture(t, dockerExecFixture{
		commandExists: false,
	})()

	cat := types.Category{ID: "docker", Name: "Docker"}
	s := NewDockerTarget(cat)

	assert.False(t, s.IsAvailable())
}

func TestDockerTarget_IsAvailable_ReturnsFalse_WhenDockerInfoFails(t *testing.T) {
	defer withDockerExecFixture(t, dockerExecFixture{
		commandExists: true,
		versionOK:     false,
	})()

	cat := types.Category{ID: "docker", Name: "Docker"}
	s := NewDockerTarget(cat)

	assert.False(t, s.IsAvailable())
}

func TestDockerTarget_IsAvailable_ReturnsTrue_WhenDockerWorks(t *testing.T) {
	defer withDockerExecFixture(t, dockerExecFixture{
		commandExists: true,
		versionOK:     true,
	})()

	cat := types.Category{ID: "docker", Name: "Docker"}
	s := NewDockerTarget(cat)

	assert.True(t, s.IsAvailable())
}

func TestDockerTarget_Scan_ReturnsEmpty_WhenNotAvailable(t *testing.T) {
	defer withDockerExecFixture(t, dockerExecFixture{
		commandExists: false,
	})()

	cat := types.Category{ID: "docker", Name: "Docker"}
	s := NewDockerTarget(cat)

	result, err := s.Scan()

	assert.NoError(t, err)
	assert.Empty(t, result.Items)
}

func TestDockerTarget_Scan_ReturnsError_WhenCommandFails(t *testing.T) {
	defer withDockerExecFixture(t, dockerExecFixture{
		commandExists: true,
		versionOK:     true,
		verboseErr:    true,
	})()

	cat := types.Category{ID: "docker", Name: "Docker"}
	s := NewDockerTarget(cat)

	result, err := s.Scan()

	assert.NoError(t, err)
	assert.NotNil(t, result.Error)
}

func TestDockerTarget_Scan_ParsesOutput(t *testing.T) {
	verboseOutput := `{"Images":[{"ID":"sha256:img1","Repository":"repo","Tag":"latest","Size":"1GB"}],"Containers":[{"Image":"repo:latest","Names":"web","Mounts":"vol1"}],"Volumes":[{"Name":"vol1","Size":"500MB"}],"BuildCache":[]}`
	summaryOutput := `{"Type":"Build Cache","TotalCount":"1","Active":"0","Size":"1GB","Reclaimable":"1GB (100%)"}`
	defer stubDockerScan(t, verboseOutput, summaryOutput)()

	cat := types.Category{ID: "docker", Name: "Docker"}
	s := NewDockerTarget(cat)

	result, err := s.Scan()

	assert.NoError(t, err)
	assert.Nil(t, result.Error)
	assert.Len(t, result.Items, 2)

	var imageItem, cacheItem *types.CleanableItem
	for i := range result.Items {
		item := &result.Items[i]
		switch {
		case strings.HasPrefix(item.Path, dockerPathPrefixImage):
			imageItem = item
		case strings.HasPrefix(item.Path, dockerPathPrefixVolume):
			t.Fatalf("docker must not scan volumes: %s", item.Path)
		case item.Path == dockerPathBuildCache:
			cacheItem = item
		}
	}

	if assert.NotNil(t, imageItem) {
		assert.Contains(t, imageItem.DisplayName, "Image: repo:latest")
		assert.Contains(t, imageItem.DisplayName, "Used By: web")
		assert.Equal(t, dockerPathPrefixImage+"sha256:img1", imageItem.Path)
		assert.Equal(t, types.ItemStatusProcessLocked, imageItem.Status)
	}
	assert.NotNil(t, cacheItem)
}

func TestDockerTarget_Scan_UsesUniqueSizeWhenPresent(t *testing.T) {
	verboseOutput := `{"Images":[{"ID":"sha256:img1","Repository":"repo","Tag":"latest","Size":"1GB","UniqueSize":"200MB"}],"Containers":[],"Volumes":[]}`
	summaryOutput := `{"Type":"Build Cache","TotalCount":"0","Active":"0","Size":"0B","Reclaimable":"0B"}`
	defer stubDockerScan(t, verboseOutput, summaryOutput)()

	cat := types.Category{ID: "docker", Name: "Docker"}
	s := NewDockerTarget(cat)

	result, err := s.Scan()

	assert.NoError(t, err)
	if assert.Len(t, result.Items, 1) {
		assert.Equal(t, parseDockerSize("200MB"), result.Items[0].Size)
		assert.Equal(t, parseDockerSize("200MB"), result.TotalSize)
	}
}

func TestDockerTarget_Scan_FallsBackToSizeWhenUniqueSizeEmpty(t *testing.T) {
	verboseOutput := `{"Images":[{"ID":"sha256:img1","Repository":"repo","Tag":"latest","Size":"1GB"}],"Containers":[],"Volumes":[]}`
	summaryOutput := `{"Type":"Build Cache","TotalCount":"0","Active":"0","Size":"0B","Reclaimable":"0B"}`
	defer stubDockerScan(t, verboseOutput, summaryOutput)()

	cat := types.Category{ID: "docker", Name: "Docker"}
	s := NewDockerTarget(cat)

	result, err := s.Scan()

	assert.NoError(t, err)
	if assert.Len(t, result.Items, 1) {
		assert.Equal(t, parseDockerSize("1GB"), result.Items[0].Size)
	}
}

func TestDockerTarget_Scan_EmptyVerboseOutput(t *testing.T) {
	summaryOutput := `{"Type":"Build Cache","TotalCount":"1","Active":"0","Size":"1GB","Reclaimable":"1GB (100%)"}`
	defer stubDockerScan(t, "", summaryOutput)()

	cat := types.Category{ID: "docker", Name: "Docker"}
	s := NewDockerTarget(cat)

	result, err := s.Scan()

	assert.NoError(t, err)
	assert.Nil(t, result.Error)
	assert.Len(t, result.Items, 1)
	assert.Equal(t, dockerPathBuildCache, result.Items[0].Path)
}

func TestDockerTarget_Scan_RegistryPortImageAddsLatestUsedBy(t *testing.T) {
	verboseOutput := `{"Images":[{"ID":"sha256:img1","Repository":"localhost:5000/myimage","Tag":"latest","Size":"1GB"}],"Containers":[{"Image":"localhost:5000/myimage","Names":"web","Mounts":""}],"Volumes":[]}`
	summaryOutput := `{"Type":"Build Cache","TotalCount":"0","Active":"0","Size":"0B","Reclaimable":"0B"}`
	defer stubDockerScan(t, verboseOutput, summaryOutput)()

	cat := types.Category{ID: "docker", Name: "Docker"}
	s := NewDockerTarget(cat)

	result, err := s.Scan()

	assert.NoError(t, err)
	assert.Len(t, result.Items, 1)
	item := result.Items[0]
	assert.Contains(t, item.DisplayName, "Image: localhost:5000/myimage:latest")
	assert.Contains(t, item.DisplayName, "Used By: web")
	assert.Equal(t, dockerPathPrefixImage+"sha256:img1", item.Path)
	assert.Equal(t, types.ItemStatusProcessLocked, item.Status)
}

func TestDockerTarget_Scan_InvalidVerboseJSON(t *testing.T) {
	defer stubDockerScan(t, "not-json", "")()

	cat := types.Category{ID: "docker", Name: "Docker"}
	s := NewDockerTarget(cat)

	result, err := s.Scan()

	assert.NoError(t, err)
	assert.NotNil(t, result.Error)
	assert.Empty(t, result.Items)
}

func TestDockerTarget_Scan_BuildCacheMissing(t *testing.T) {
	verboseOutput := `{"Images":[{"ID":"sha256:img1","Repository":"repo","Tag":"latest","Size":"1GB"}],"Containers":[],"Volumes":[{"Name":"vol1","Size":"500MB"}]}`
	summaryOutput := `{"Type":"Images","TotalCount":"1","Active":"0","Size":"1GB","Reclaimable":"1GB (100%)"}`
	defer stubDockerScan(t, verboseOutput, summaryOutput)()

	cat := types.Category{ID: "docker", Name: "Docker"}
	s := NewDockerTarget(cat)

	result, err := s.Scan()

	assert.NoError(t, err)
	assert.Nil(t, result.Error)
	assert.Len(t, result.Items, 1)
	for _, item := range result.Items {
		assert.NotEqual(t, dockerPathBuildCache, item.Path)
	}
}

func TestDockerTarget_Scan_UntaggedImageLabel(t *testing.T) {
	verboseOutput := `{"Images":[{"ID":"sha256:img1","Repository":"<none>","Tag":"<none>","Size":"1GB"}],"Containers":[{"Image":"sha256:img1","Names":"worker","Mounts":""}],"Volumes":[]}`
	defer stubDockerScan(t, verboseOutput, `{"Type":"Build Cache","TotalCount":"0","Active":"0","Size":"0B","Reclaimable":"0B"}`)()

	cat := types.Category{ID: "docker", Name: "Docker"}
	s := NewDockerTarget(cat)

	result, err := s.Scan()

	assert.NoError(t, err)
	assert.Nil(t, result.Error)
	if assert.Len(t, result.Items, 1) {
		assert.Contains(t, result.Items[0].DisplayName, "Image: untagged@img1")
		assert.Contains(t, result.Items[0].DisplayName, "Used By: worker")
		assert.Equal(t, dockerPathPrefixImage+"sha256:img1", result.Items[0].Path)
	}
}

func TestDockerTarget_Scan_MultiTagImagesHaveUniquePaths(t *testing.T) {
	verboseOutput := `{"Images":[{"ID":"sha256:img1","Repository":"repo","Tag":"latest","Size":"1GB"},{"ID":"sha256:img1","Repository":"repo","Tag":"dev","Size":"1GB"}],"Containers":[],"Volumes":[]}`
	defer stubDockerScan(t, verboseOutput, `{"Type":"Build Cache","TotalCount":"0","Active":"0","Size":"0B","Reclaimable":"0B"}`)()

	cat := types.Category{ID: "docker", Name: "Docker"}
	s := NewDockerTarget(cat)

	result, err := s.Scan()

	assert.NoError(t, err)
	if assert.Len(t, result.Items, 1) {
		assert.Contains(t, result.Items[0].DisplayName, "Image: repo:dev")
		assert.Contains(t, result.Items[0].DisplayName, "(+1 tags)")
		assert.Equal(t, dockerPathPrefixImage+"sha256:img1", result.Items[0].Path)
		assert.Equal(t, parseDockerSize("1GB"), result.TotalSize)
	}
}

func TestDockerTarget_Clean_ImagesAndBuildCacheOnly(t *testing.T) {
	original := execCommand
	defer func() { execCommand = original }()

	execCommand = func(_ string, _ ...string) *exec.Cmd {
		return exec.Command("true")
	}

	cat := types.Category{ID: "docker", Name: "Docker"}
	s := NewDockerTarget(cat)

	items := []types.CleanableItem{
		{Path: dockerPathPrefixImage + "sha256:abc", Size: 1000},
		{Path: dockerPathBuildCache, Size: 4000},
	}

	result, err := s.Clean(items)

	assert.NoError(t, err)
	assert.Empty(t, result.Errors)
	assert.Equal(t, int64(5000), result.FreedSpace)
	assert.Equal(t, 2, result.CleanedItems)
}

func TestDockerTarget_Clean_RecordsErrors(t *testing.T) {
	original := execCommand
	defer func() { execCommand = original }()

	execCommand = func(_ string, _ ...string) *exec.Cmd {
		return exec.Command("false")
	}

	cat := types.Category{ID: "docker", Name: "Docker"}
	s := NewDockerTarget(cat)

	items := []types.CleanableItem{
		{Path: dockerPathPrefixImage + "sha256:abc", Size: 1000},
	}

	result, err := s.Clean(items)

	assert.NoError(t, err)
	assert.NotEmpty(t, result.Errors)
	assert.Equal(t, int64(0), result.FreedSpace)
	assert.Equal(t, 0, result.CleanedItems)
}

func TestDockerTarget_Clean_RejectsUnknownPath(t *testing.T) {
	original := execCommand
	defer func() { execCommand = original }()

	execCommand = func(_ string, _ ...string) *exec.Cmd {
		return exec.Command("true")
	}

	cat := types.Category{ID: "docker", Name: "Docker"}
	s := NewDockerTarget(cat)

	items := []types.CleanableItem{
		{Path: "docker:unknown", Size: 1000},
	}

	result, err := s.Clean(items)

	assert.NoError(t, err)
	require.Len(t, result.Errors, 1)
	assert.Contains(t, result.Errors[0], "docker:unknown: unsupported item for docker")
	assert.Equal(t, int64(0), result.FreedSpace)
	assert.Equal(t, 0, result.CleanedItems)
}

func TestDockerFetchVerboseDf_SaysItTimedOut(t *testing.T) {
	originalCommand, originalTimeout := execCommandContext, dockerUsageTimeout
	t.Cleanup(func() { execCommandContext, dockerUsageTimeout = originalCommand, originalTimeout })
	dockerUsageTimeout = 50 * time.Millisecond
	execCommandContext = func(ctx context.Context, _ string, _ ...string) *exec.Cmd {
		return exec.CommandContext(ctx, "/bin/sleep", "5")
	}

	_, err := (&DockerTarget{}).fetchVerboseDf()

	require.ErrorContains(t, err, "didn't finish within")
}
