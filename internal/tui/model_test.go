package tui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/2ykwang/mac-cleanup-go/internal/styles"
	"github.com/2ykwang/mac-cleanup-go/internal/target"
	"github.com/2ykwang/mac-cleanup-go/internal/types"
	"github.com/2ykwang/mac-cleanup-go/internal/userconfig"
)

// Test fixtures

func newTestModel() *Model {
	m := &Model{}
	m.results = make([]*types.ScanResult, 0)
	m.resultMap = make(map[string]*types.ScanResult)
	m.selected = make(map[string]bool)
	m.selectedOrder = make([]string, 0)
	m.excluded = make(map[string]map[string]bool)
	m.drillDownStack = make([]drillDownState, 0)
	m.view = ViewList
	m.width = 80
	m.height = 24
	m.confirmChoice = confirmCancel
	m.scanDoneIDs = make(map[string]bool)
	m.userConfig = &userconfig.UserConfig{ExcludedPaths: make(map[string][]string)}
	m.recentDeleted = NewRingBuffer[DeletedItemEntry](defaultRecentItemsCapacity)
	m.styles = styles.New(true)
	return m
}

type testTarget struct {
	category  types.Category
	available bool
}

func (s testTarget) Scan() (*types.ScanResult, error) {
	return types.NewScanResult(s.category), nil
}

func (s testTarget) Category() types.Category {
	return s.category
}

func (s testTarget) IsAvailable() bool {
	return s.available
}

func TestNewModel_InvalidBuiltin_ShowsError(t *testing.T) {
	cfg := &types.Config{
		Categories: []types.Category{
			{ID: "unknown", Name: "Unknown", Method: types.MethodBuiltin, Safety: types.SafetyLevelSafe},
		},
	}

	m := NewModel(cfg, "test")

	require.Error(t, m.err)
	assert.True(t, strings.HasPrefix(m.View().Content, "Error:"), "expected error view")
}

func TestHandleReportKey_ScrollClamped(t *testing.T) {
	m := newTestModel()
	m.view = ViewReport
	m.height = 15
	m.report = &types.Report{}
	m.reportLines = make([]string, 20)
	m.reportScroll = 16

	m.handleReportKey(tea.KeyPressMsg{Code: tea.KeyDown})
	assert.Equal(t, 16, m.reportScroll)

	m.handleReportKey(tea.KeyPressMsg{Code: tea.KeyUp})
	assert.Equal(t, 15, m.reportScroll)
}

func TestHandleCleanDoneMsg_SetsReportAndClearsRecentDeleted(t *testing.T) {
	m := newTestModel()
	m.view = ViewCleaning
	m.startTime = time.Now().Add(-time.Second)
	m.recentDeleted.Push(DeletedItemEntry{Name: "test"})
	report := &types.Report{}

	m.handleCleanDone(cleanDoneMsg{report: report})

	assert.Equal(t, ViewReport, m.view)
	assert.Equal(t, report, m.report)
	assert.Equal(t, 0, m.recentDeleted.Len())
	assert.Greater(t, m.report.Duration, time.Duration(0))
}

func TestHandleScanResult_AddsErrorAndMarksComplete(t *testing.T) {
	m := newTestModel()
	m.scanning = true
	m.scanTotal = 1
	result := types.NewScanResult(types.Category{ID: "test", Name: "Test"})
	result.Items = []types.CleanableItem{{Path: "/tmp/a", Size: 10}}
	result.TotalSize = 10
	result.Error = errors.New("scan failed")

	m.handleScanResult(result)

	assert.Len(t, m.scanErrors, 1)
	assert.Equal(t, 1, len(m.results))
	assert.Equal(t, result, m.resultMap["test"])
	assert.False(t, m.scanning)
}

func TestUpdate_CleanProgressMsg_UpdatesCleaningState(t *testing.T) {
	m := newTestModel()
	m.view = ViewCleaning
	m.cleanProgressChan = make(chan cleanProgressMsg, 1)
	m.cleanDoneChan = make(chan cleanDoneMsg, 1)
	m.cleanCategoryDoneCh = make(chan cleanCategoryDoneMsg, 1)
	m.cleanItemDoneChan = make(chan cleanItemDoneMsg, 1)

	msg := cleanProgressMsg{
		categoryName: "Test Category",
		currentItem:  "item1",
		current:      2,
		total:        5,
	}

	m.Update(msg)

	assert.Equal(t, "Test Category", m.cleaningCategory)
	assert.Equal(t, "item1", m.cleaningItem)
	assert.Equal(t, 2, m.cleaningCurrent)
	assert.Equal(t, 5, m.cleaningTotal)
}

func TestUpdate_WindowSizeMsg_UpdatesLayout(t *testing.T) {
	m := newTestModel()

	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})

	assert.Equal(t, 120, m.width)
	assert.Equal(t, 40, m.height)
	assert.Equal(t, 120, m.help.Width())
}

func TestUpdate_VersionCheckMsg_UpdatesVersionState(t *testing.T) {
	m := newTestModel()
	m.currentVersion = "1.0.0"

	m.Update(versionCheckMsg{
		latestVersion:   "1.2.0",
		updateAvailable: true,
	})

	assert.Equal(t, "1.2.0", m.latestVersion)
	assert.True(t, m.updateAvailable)
}

func TestUpdate_VersionCheckMsg_NoUpdate(t *testing.T) {
	m := newTestModel()
	m.currentVersion = "1.2.0"

	m.Update(versionCheckMsg{
		latestVersion:   "1.2.0",
		updateAvailable: false,
	})

	assert.Equal(t, "1.2.0", m.latestVersion)
	assert.False(t, m.updateAvailable)
}

func TestViewList_ShowsUpdateNotification(t *testing.T) {
	m := newTestModelWithResults()
	m.currentVersion = "1.0.0"
	m.latestVersion = "1.2.0"
	m.updateAvailable = true

	output := m.viewList()

	assert.Contains(t, output, "Update available")
	assert.Contains(t, output, "1.0.0")
	assert.Contains(t, output, "1.2.0")
	assert.Contains(t, output, "mac-cleanup update")
}

func TestViewList_HidesUpdateNotification_WhenNoUpdate(t *testing.T) {
	m := newTestModelWithResults()
	m.currentVersion = "1.2.0"
	m.latestVersion = "1.2.0"
	m.updateAvailable = false

	output := m.viewList()

	assert.NotContains(t, output, "Update available")
}

func TestViewList_HidesUpdateNotification_WhenLatestVersionEmpty(t *testing.T) {
	m := newTestModelWithResults()
	m.currentVersion = "1.0.0"
	m.latestVersion = ""
	m.updateAvailable = true // even if true, should hide when latestVersion empty

	output := m.viewList()

	assert.NotContains(t, output, "Update available")
}

func newTestModelWithResults() *Model {
	m := newTestModel()
	m.results = []*types.ScanResult{
		{
			Category:  types.Category{ID: "cat1", Name: "Chrome Cache", Safety: types.SafetyLevelSafe},
			TotalSize: 1000,
			Items:     []types.CleanableItem{{Path: "/path/1", Size: 500}, {Path: "/path/2", Size: 500}},
		},
		{
			Category:  types.Category{ID: "cat2", Name: "npm Cache", Safety: types.SafetyLevelSafe},
			TotalSize: 2000,
			Items:     []types.CleanableItem{{Path: "/path/3", Size: 2000}},
		},
		{
			Category:  types.Category{ID: "cat3", Name: "Xcode Archives", Safety: types.SafetyLevelRisky},
			TotalSize: 3000,
			Items:     []types.CleanableItem{{Path: "/path/4", Size: 3000}},
		},
	}
	for _, r := range m.results {
		m.resultMap[r.Category.ID] = r
	}
	return m
}

func newTestModelWithManualCategory() *Model {
	m := newTestModel()
	m.results = []*types.ScanResult{
		{
			Category:  types.Category{ID: "cat1", Name: "Chrome Cache", Safety: types.SafetyLevelSafe},
			TotalSize: 1000,
			Items:     []types.CleanableItem{{Path: "/path/1", Size: 500}, {Path: "/path/2", Size: 500}},
		},
		{
			Category:  types.Category{ID: "cat2", Name: "npm Cache", Safety: types.SafetyLevelSafe},
			TotalSize: 2000,
			Items:     []types.CleanableItem{{Path: "/path/3", Size: 2000}},
		},
		{
			Category:  types.Category{ID: "manual-cat", Name: "Telegram DB", Safety: types.SafetyLevelRisky, Method: types.MethodManual},
			TotalSize: 5000,
			Items:     []types.CleanableItem{{Path: "/path/5", Size: 5000}},
		},
		{
			Category:  types.Category{ID: "cat3", Name: "Xcode Archives", Safety: types.SafetyLevelRisky},
			TotalSize: 3000,
			Items:     []types.CleanableItem{{Path: "/path/4", Size: 3000}},
		},
	}
	for _, r := range m.results {
		m.resultMap[r.Category.ID] = r
	}
	return m
}

// Navigation tests

func TestHandleListKey_CursorDown(t *testing.T) {
	m := newTestModelWithResults()

	m.handleListKey(tea.KeyPressMsg{Code: tea.KeyDown})

	assert.Equal(t, 1, m.cursor)
}

func TestHandleListKey_CursorUp(t *testing.T) {
	m := newTestModelWithResults()
	m.cursor = 2

	m.handleListKey(tea.KeyPressMsg{Code: tea.KeyUp})

	assert.Equal(t, 1, m.cursor)
}

func TestHandleListKey_CursorBoundsTop(t *testing.T) {
	m := newTestModelWithResults()
	m.cursor = 0

	m.handleListKey(tea.KeyPressMsg{Code: tea.KeyUp})

	assert.Equal(t, 0, m.cursor, "cursor should not go below 0")
}

func TestHandleListKey_CursorBoundsBottom(t *testing.T) {
	m := newTestModelWithResults()
	m.cursor = len(m.results) - 1

	m.handleListKey(tea.KeyPressMsg{Code: tea.KeyDown})

	assert.Equal(t, len(m.results)-1, m.cursor, "cursor should not exceed results length")
}

// Selection tests

func TestHandleListKey_ToggleSelection(t *testing.T) {
	m := newTestModelWithResults()
	m.cursor = 0

	// Select
	m.handleListKey(tea.KeyPressMsg{Code: tea.KeySpace})
	assert.True(t, m.selected["cat1"])

	// Deselect
	m.handleListKey(tea.KeyPressMsg{Code: tea.KeySpace})
	assert.False(t, m.selected["cat1"])
}

func TestHandleListKey_SelectAll(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	m := newTestModelWithResults()

	m.handleListKey(tea.KeyPressMsg{Code: 'a', Text: "a"})

	assert.True(t, m.selected["cat1"])
	assert.True(t, m.selected["cat2"])
	assert.True(t, m.selected["cat3"])
}

func TestHandleListKey_DeselectAll(t *testing.T) {
	m := newTestModelWithResults()
	m.selected["cat1"] = true
	m.selected["cat2"] = true

	m.handleListKey(tea.KeyPressMsg{Code: 'd', Text: "d"})

	assert.False(t, m.selected["cat1"])
	assert.False(t, m.selected["cat2"])
}

func TestHandleListKey_RiskyAutoExclude(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	m := newTestModelWithResults()
	m.cursor = 2 // Xcode Archives (risky)

	m.handleListKey(tea.KeyPressMsg{Code: tea.KeySpace})

	assert.True(t, m.selected["cat3"])
	assert.True(t, m.excluded["cat3"]["/path/4"], "risky items should be auto-excluded")
}

// Helper function tests

func TestHasSelection(t *testing.T) {
	m := newTestModel()

	assert.False(t, m.hasSelection())

	m.selected["cat1"] = true
	assert.True(t, m.hasSelection())
}

func TestGetSelectedCount(t *testing.T) {
	m := newTestModel()
	m.selected["cat1"] = true
	m.selected["cat2"] = true
	m.selected["cat3"] = false

	assert.Equal(t, 2, m.getSelectedCount())
}

func TestGetSelectedSize(t *testing.T) {
	m := newTestModelWithResults()
	m.selected["cat1"] = true
	m.selected["cat2"] = true

	assert.Equal(t, int64(3000), m.getSelectedSize())
}

func TestGetSelectedSize_WithExclusions(t *testing.T) {
	m := newTestModelWithResults()
	m.selected["cat1"] = true
	m.excluded["cat1"] = map[string]bool{"/path/1": true}

	// cat1 has 2 items: /path/1 (500) excluded, /path/2 (500) included
	assert.Equal(t, int64(500), m.getSelectedSize())
}

func TestGetEffectiveSize(t *testing.T) {
	m := newTestModelWithResults()
	r := m.results[0] // cat1 with 1000 total

	// No exclusions
	assert.Equal(t, int64(1000), m.getEffectiveSize(r))

	// With exclusion
	m.excluded["cat1"] = map[string]bool{"/path/1": true}
	assert.Equal(t, int64(500), m.getEffectiveSize(r))
}

func TestGetEffectiveSize_SkipsLockedItems(t *testing.T) {
	m := newTestModelWithResults()
	r := m.results[0] // cat1 with 1000 total

	r.Items[0].Status = types.ItemStatusProcessLocked

	assert.Equal(t, int64(500), m.getEffectiveSize(r))
}

func TestAutoExcludeCategory_SkipsLockedItems(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	m := newTestModel()
	r := types.NewScanResult(types.Category{ID: "cat1"})
	r.Items = []types.CleanableItem{
		{Path: "/path/1", Status: types.ItemStatusProcessLocked},
		{Path: "/path/2", Status: types.ItemStatusAvailable},
	}

	m.autoExcludeCategory("cat1", r)

	assert.False(t, m.isExcluded("cat1", "/path/1"))
	assert.True(t, m.isExcluded("cat1", "/path/2"))
}

func TestGetSelectedResults(t *testing.T) {
	m := newTestModelWithResults()
	m.selected["cat1"] = true
	m.selected["cat3"] = true

	selected := m.getSelectedResults()

	assert.Len(t, selected, 2)
	assert.Equal(t, "cat1", selected[0].Category.ID)
	assert.Equal(t, "cat3", selected[1].Category.ID)
}

func TestGetSelectedResults_SelectionOrder(t *testing.T) {
	m := newTestModelWithResults()
	m.addSelected("cat2")
	m.addSelected("cat1")

	selected := m.getSelectedResults()

	assert.Len(t, selected, 2)
	assert.Equal(t, "cat2", selected[0].Category.ID)
	assert.Equal(t, "cat1", selected[1].Category.ID)
}

func TestRemoveSelected_UpdatesOrder(t *testing.T) {
	m := newTestModelWithResults()
	m.addSelected("cat1")
	m.addSelected("cat2")
	m.addSelected("cat3")
	m.removeSelected("cat2")

	selected := m.getSelectedResults()

	assert.Len(t, selected, 2)
	assert.Equal(t, "cat1", selected[0].Category.ID)
	assert.Equal(t, "cat3", selected[1].Category.ID)
}

func TestClearSelections_ResetsSelectionState(t *testing.T) {
	m := newTestModelWithResults()
	m.addSelected("cat1")
	m.addSelected("cat2")

	m.clearSelections()

	assert.Empty(t, m.selected)
	assert.Empty(t, m.selectedOrder)
	assert.False(t, m.hasSelection())
}

func TestAddSelected_DedupesOrder(t *testing.T) {
	m := newTestModelWithResults()
	m.addSelected("cat2")
	m.addSelected("cat2")

	selected := m.getSelectedResults()

	assert.Len(t, selected, 1)
	assert.Equal(t, "cat2", selected[0].Category.ID)
	assert.Len(t, m.selectedOrder, 1)
}

func TestRemoveSelected_MissingID(t *testing.T) {
	m := newTestModelWithResults()
	m.addSelected("cat1")

	m.removeSelected("missing")

	selected := m.getSelectedResults()
	assert.Len(t, selected, 1)
	assert.Equal(t, "cat1", selected[0].Category.ID)
}

func TestGetAvailableSize(t *testing.T) {
	m := newTestModelWithResults()

	assert.Equal(t, int64(6000), m.getAvailableSize())
}

// Exclusion tests

func TestIsExcluded(t *testing.T) {
	m := newTestModel()

	assert.False(t, m.isExcluded("cat1", "/path/1"))

	m.excluded["cat1"] = map[string]bool{"/path/1": true}
	assert.True(t, m.isExcluded("cat1", "/path/1"))
	assert.False(t, m.isExcluded("cat1", "/path/2"))
}

func TestToggleExclude(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	m := newTestModel()
	m.userConfig = &userconfig.UserConfig{ExcludedPaths: make(map[string][]string)}

	m.toggleExclude("cat1", "/path/1")
	assert.True(t, m.excluded["cat1"]["/path/1"])

	m.toggleExclude("cat1", "/path/1")
	assert.False(t, m.excluded["cat1"]["/path/1"])
}

// View state tests

func TestHandleListKey_EnterPreview(t *testing.T) {
	m := newTestModelWithResults()
	m.selected["cat1"] = true

	m.handleListKey(tea.KeyPressMsg{Code: tea.KeyEnter})

	assert.Equal(t, ViewPreview, m.view)
	assert.Equal(t, "cat1", m.previewCatID)
	assert.True(t, m.isSectionCollapsed("cat1"))
}

func TestHandleListKey_EnterPreview_NoSelection_ShowsHint(t *testing.T) {
	m := newTestModelWithResults()

	m.handleListKey(tea.KeyPressMsg{Code: tea.KeyEnter})

	assert.Equal(t, ViewList, m.view, "should stay in list view when nothing selected")
	assert.True(t, m.showHint, "should show hint when enter pressed without selection")
}

func TestHandleListKey_EnterPreview_WithSelection_DoesNotShowHint(t *testing.T) {
	m := newTestModelWithResults()
	m.selected["cat1"] = true

	m.handleListKey(tea.KeyPressMsg{Code: tea.KeyEnter})

	assert.False(t, m.showHint, "hint should not appear when user has a selection")
}

func TestHandleListKey_HintDismissedByEsc(t *testing.T) {
	m := newTestModelWithResults()
	m.showHint = true

	m.handleListKey(tea.KeyPressMsg{Code: tea.KeyEsc})

	assert.False(t, m.showHint, "esc should dismiss hint")
}

func TestHandleListKey_HintNotDismissedByOtherKeys(t *testing.T) {
	m := newTestModelWithResults()
	m.showHint = true

	m.handleListKey(tea.KeyPressMsg{Code: tea.KeyDown})

	assert.True(t, m.showHint, "non-esc key should not dismiss hint")
}

func TestHandlePreviewKey_Back(t *testing.T) {
	m := newTestModelWithResults()
	m.view = ViewPreview
	m.selected["cat1"] = true
	m.previewCatID = "cat1"

	m.handlePreviewKey(tea.KeyPressMsg{Code: tea.KeyEsc})

	assert.Equal(t, ViewList, m.view)
}

func TestHandlePreviewKey_Confirm(t *testing.T) {
	m := newTestModelWithResults()
	m.view = ViewPreview
	m.selected["cat1"] = true
	m.previewCatID = "cat1"

	m.handlePreviewKey(tea.KeyPressMsg{Code: 'y', Text: "y"})

	assert.Equal(t, ViewConfirm, m.view)
	assert.Equal(t, confirmCancel, m.confirmChoice)
}

// Open in Finder tests
func TestHandlePreviewKey_OpenInFinder_NonExistentPath(t *testing.T) {
	m := newTestModelWithResults()
	m.view = ViewPreview
	m.selected["cat1"] = true
	m.previewCatID = "cat1"
	m.previewItemIndex = 0 // /path/1 (non-existent)

	m.handlePreviewKey(tea.KeyPressMsg{Code: 'o', Text: "o"})

	assert.Equal(t, "Path not found", m.statusMessage)
}

func TestHandlePreviewKey_OpenInFinder_ClearsStatusOnSuccess(t *testing.T) {
	m := newTestModelWithResults()
	m.view = ViewPreview
	m.selected["cat1"] = true
	m.previewCatID = "cat1"
	m.previewItemIndex = 0
	m.statusMessage = "Previous error" // Pre-existing status

	// This will fail because path doesn't exist, but tests the flow
	m.handlePreviewKey(tea.KeyPressMsg{Code: 'o', Text: "o"})

	// Since path doesn't exist, it should set error message
	assert.Equal(t, "Path not found", m.statusMessage)
}

func TestHandleDrillDownKey_OpenInFinder_NonExistentPath(t *testing.T) {
	m := newTestModelWithResults()
	m.view = ViewPreview
	m.selected["cat1"] = true
	m.previewCatID = "cat1"
	// Set up drill down state with non-existent path
	m.drillDownStack = []drillDownState{
		{
			path:   "/nonexistent/dir",
			items:  []types.CleanableItem{{Path: "/nonexistent/file", Name: "file", Size: 100, IsDirectory: false}},
			cursor: 0,
			scroll: 0,
		},
	}

	m.handleDrillDownKey(tea.KeyPressMsg{Code: 'o', Text: "o"})

	assert.Equal(t, "Path not found", m.statusMessage)
}

// Layout helper tests

func TestCountLines(t *testing.T) {
	assert.Equal(t, 0, countLines(""))
	assert.Equal(t, 1, countLines("hello"))
	assert.Equal(t, 2, countLines("hello\nworld"))
	assert.Equal(t, 3, countLines("a\nb\nc"))
}

func TestAvailableLines(t *testing.T) {
	m := newTestModel()
	m.height = 30

	header := "line1\nline2\nline3\n" // 4 lines
	footer := "footer1\nfooter2"      // 2 lines

	available := m.availableLines(header, footer)
	assert.Equal(t, 30-6, available)
}

func TestAvailableLines_Minimum(t *testing.T) {
	m := newTestModel()
	m.height = 5

	header := "line1\nline2\nline3\n"
	footer := "footer1\nfooter2"

	available := m.availableLines(header, footer)
	assert.Equal(t, 3, available, "should return minimum of 3")
}

func TestAdjustScrollFor(t *testing.T) {
	// Cursor at top, scroll should follow
	assert.Equal(t, 0, adjustScrollFor(0, 5, 10, 20))

	// Cursor below visible area
	assert.Equal(t, 6, adjustScrollFor(15, 0, 10, 20))

	// Cursor within visible area
	assert.Equal(t, 5, adjustScrollFor(10, 5, 10, 20))
}

// View output tests

func TestViewList_ContainsHeader(t *testing.T) {
	m := newTestModelWithResults()

	output := m.viewList()

	assert.Contains(t, output, "Mac Cleanup")
}

func TestViewList_ContainsLegend(t *testing.T) {
	m := newTestModelWithResults()

	output := m.viewList()

	assert.Contains(t, output, "Safe")
	assert.Contains(t, output, "Moderate")
	assert.Contains(t, output, "Risky")
}

func TestViewList_ContainsResults(t *testing.T) {
	m := newTestModelWithResults()

	output := m.viewList()

	assert.Contains(t, output, "Chrome Cache")
	assert.Contains(t, output, "npm Cache")
	assert.Contains(t, output, "Xcode Archives")
}

func TestStartScan_NoAvailableTargetsStopsScanning(t *testing.T) {
	m := newTestModel()
	m.scanning = true
	m.registry = target.NewRegistry()
	m.config = &types.Config{
		Categories: []types.Category{{ID: "cat1", Name: "Cat 1", Safety: types.SafetyLevelSafe}},
	}

	cmd := m.startScan()

	assert.Nil(t, cmd)
	assert.False(t, m.scanning)
	assert.Empty(t, m.results)
}

func TestRenderListItem_ScanningShowsPlaceholderCounts(t *testing.T) {
	m := newTestModel()
	m.scanning = true
	result := types.NewScanResult(types.Category{ID: "cat1", Name: "Test Cat", Safety: types.SafetyLevelSafe})

	nameWidth, sizeWidth, countWidth := m.listColumnWidths()
	output := m.renderListItem(0, result, nameWidth, sizeWidth, countWidth)

	assert.Contains(t, output, fmt.Sprintf("%*s", sizeWidth, "-"))
	assert.Contains(t, output, fmt.Sprintf("%*s", countWidth, "-"))
}

func TestHandleScanResult_UpdatesExistingEntry(t *testing.T) {
	cat := types.Category{ID: "cat1", Name: "Cat 1", Safety: types.SafetyLevelSafe}
	m := newTestModel()
	m.config = &types.Config{Categories: []types.Category{cat}}
	m.scanning = true
	m.scanUnchecked = 2

	m.handleTargetChecked(targetCheckedMsg{target: testTarget{category: cat}, available: true})

	result := types.NewScanResult(cat)
	result.Items = []types.CleanableItem{{Path: "/tmp/a", Size: 64}}
	result.TotalSize = 64
	result.TotalFileCount = 1
	m.handleScanResult(result)

	updated := m.resultMap["cat1"]
	if assert.NotNil(t, updated) {
		assert.Equal(t, int64(64), updated.TotalSize)
		assert.Equal(t, int64(1), updated.TotalFileCount)
		assert.Len(t, updated.Items, 1)
	}
}

func TestHandleScanResult_FinalizeRemovesZeroSize(t *testing.T) {
	cat := types.Category{ID: "cat1", Name: "Cat 1", Safety: types.SafetyLevelSafe}
	m := newTestModel()
	m.config = &types.Config{Categories: []types.Category{cat}}
	m.scanning = true
	m.scanUnchecked = 1

	m.handleTargetChecked(targetCheckedMsg{target: testTarget{category: cat}, available: true})

	result := types.NewScanResult(cat)
	m.handleScanResult(result)

	assert.False(t, m.scanning)
	assert.Empty(t, m.results)
	assert.Empty(t, m.resultMap)
}

func TestHandleListKey_Scanning_AllowsSelection(t *testing.T) {
	m := newTestModelWithResults()
	m.scanning = true

	m.handleListKey(tea.KeyPressMsg{Code: tea.KeySpace})

	assert.True(t, m.selected["cat1"])
}

func TestAddSelected_Scanning_BlocksRiskyCategory(t *testing.T) {
	m := newTestModelWithResults()
	m.scanning = true

	m.addSelected("cat3") // cat3 is risky

	assert.False(t, m.selected["cat3"])
}

func TestAddSelected_Scanning_AllowsSafeCategory(t *testing.T) {
	m := newTestModelWithResults()
	m.scanning = true

	m.addSelected("cat1") // cat1 is safe

	assert.True(t, m.selected["cat1"])
}

func TestAddSelected_NotScanning_AllowsRiskyCategory(t *testing.T) {
	m := newTestModelWithResults()
	m.scanning = false

	m.addSelected("cat3") // cat3 is risky

	assert.True(t, m.selected["cat3"])
}

func TestListColumnWidths_CappedAtMax(t *testing.T) {
	m := newTestModel()
	m.width = 200

	nameWidth, sizeWidth, countWidth := m.listColumnWidths()

	assert.Equal(t, colName, nameWidth)
	assert.Equal(t, colSize, sizeWidth)
	assert.Equal(t, colNum, countWidth)
}

func TestListColumnWidths_ShrinksWithWidth(t *testing.T) {
	m := newTestModel()
	m.width = 40

	nameWidth, sizeWidth, countWidth := m.listColumnWidths()

	assert.GreaterOrEqual(t, nameWidth, 1)
	assert.GreaterOrEqual(t, sizeWidth, 1)
	assert.GreaterOrEqual(t, countWidth, 1)
	assert.Less(t, nameWidth+sizeWidth+countWidth, colName+colSize+colNum)
}

func TestPreviewColumnWidths_PathExpands(t *testing.T) {
	m := newTestModel()
	m.width = 120

	pathWidth, sizeWidth, ageWidth := m.previewColumnWidths()

	assert.GreaterOrEqual(t, pathWidth, 1)
	assert.GreaterOrEqual(t, sizeWidth, 1)
	assert.GreaterOrEqual(t, ageWidth, 1)
}

func TestNameSizeColumns_AllowOverflow(t *testing.T) {
	m := newTestModel()
	m.width = 140

	nameWidth, sizeWidth := m.nameSizeColumns(2, true)

	assert.Greater(t, nameWidth, colName-1)
	assert.Greater(t, sizeWidth, colSize-1)
}

func TestViewList_ContainsFooterShortcuts(t *testing.T) {
	m := newTestModelWithResults()

	output := m.viewList()

	// Footer shows help component with key bindings
	assert.Contains(t, output, "up")
	assert.Contains(t, output, "select")
	assert.Contains(t, output, "help")
}

func TestViewList_ShowsSelectedIndicator(t *testing.T) {
	m := newTestModelWithResults()
	m.selected["cat1"] = true

	output := m.viewList()

	assert.Contains(t, output, "[✓]")
	assert.Contains(t, output, "Selected:")
}

func TestViewList_EmptyResults(t *testing.T) {
	m := newTestModel()

	output := m.viewList()

	assert.Contains(t, output, "No items to clean")
}

func TestViewPreview_ContainsHeader(t *testing.T) {
	m := newTestModelWithResults()
	m.view = ViewPreview
	m.selected["cat1"] = true
	m.previewCatID = "cat1"

	output := m.viewPreview()

	assert.Contains(t, output, "Cleanup Preview")
	assert.Contains(t, output, "Selected:")
}

func TestViewPreview_ContainsCategoryInfo(t *testing.T) {
	m := newTestModelWithResults()
	m.view = ViewPreview
	m.selected["cat1"] = true
	m.selected["cat2"] = true
	m.previewCatID = "cat1"
	m.initializePreviewSections()
	m.expandCurrentSection()

	output := m.viewPreview()

	assert.Contains(t, output, "Chrome Cache")
	assert.Contains(t, output, "[Safe]")
}

func TestViewPreview_ShowsDeleteNextStepHint(t *testing.T) {
	m := newTestModelWithResults()
	m.view = ViewPreview
	m.selected["cat1"] = true
	m.selected["cat2"] = true
	m.previewCatID = "cat1"
	m.initializePreviewSections()

	output := m.viewPreview()

	assert.Contains(t, output, "Next: press")
	assert.Contains(t, output, "delete confirmation")
	assert.NotContains(t, output, "All sections are collapsed")
}

func TestViewPreview_ShowsAccordionIndicators(t *testing.T) {
	m := newTestModelWithResults()
	m.view = ViewPreview
	m.selected["cat1"] = true
	m.selected["cat2"] = true
	m.previewCatID = "cat1"
	m.initializePreviewSections()
	m.expandCurrentSection()
	m.previewCollapsed["cat2"] = true

	output := m.viewPreview()

	assert.Contains(t, output, "▼", "expanded section indicator should be rendered")
	assert.Contains(t, output, "▶", "collapsed section indicator should be rendered")
}

func TestRenderSectionLine_ColumnsAligned(t *testing.T) {
	m := newTestModelWithResults()
	m.selected["cat1"] = true
	m.selected["cat2"] = true
	m.previewCatID = "cat1"
	m.initializePreviewSections()

	r1 := m.resultMap["cat1"]
	r2 := m.resultMap["cat2"]
	require.NotNil(t, r1)
	require.NotNil(t, r2)

	line1 := ansi.Strip(m.renderSectionLine(r1, true, false))
	line2 := ansi.Strip(m.renderSectionLine(r2, false, false))

	size1 := formatSize(m.getEffectiveSize(r1))
	size2 := formatSize(m.getEffectiveSize(r2))
	count1 := fmt.Sprintf("%d files", r1.TotalFileCount)
	count2 := fmt.Sprintf("%d files", r2.TotalFileCount)

	// Size column is right-aligned, so verify the end position (not start) matches.
	assert.Equal(t,
		strings.Index(line1, size1)+len(size1),
		strings.Index(line2, size2)+len(size2),
		"size column should end at same position")
	assert.Equal(t, strings.Index(line1, count1), strings.Index(line2, count2), "count column should start at same position")
}

func TestViewPreview_ContainsItems(t *testing.T) {
	m := newTestModelWithResults()
	m.view = ViewPreview
	m.selected["cat1"] = true
	m.previewCatID = "cat1"
	m.initializePreviewSections()
	m.expandCurrentSection()

	output := m.viewPreview()

	assert.Contains(t, output, "/path/1")
	assert.Contains(t, output, "/path/2")
}

func TestViewPreview_UsesDisplayNameWhenPresent(t *testing.T) {
	m := newTestModelWithResults()
	m.view = ViewPreview
	m.selected["cat1"] = true
	m.previewCatID = "cat1"
	m.initializePreviewSections()
	m.expandCurrentSection()
	m.results[0].Items = []types.CleanableItem{
		{Path: "/path/1", DisplayName: "Pretty Name", Size: 500},
	}

	output := m.viewPreview()

	assert.Contains(t, output, "Pretty Name")
	assert.NotContains(t, output, "/path/1")
}

func TestViewPreview_ShowsLockedItemIndicator(t *testing.T) {
	m := newTestModelWithResults()
	m.view = ViewPreview
	m.selected["cat1"] = true
	m.previewCatID = "cat1"
	m.initializePreviewSections()
	m.expandCurrentSection()
	m.results[0].Items[0].Status = types.ItemStatusProcessLocked

	output := m.viewPreview()

	assert.Contains(t, output, " - ")
}

func TestViewPreview_ShowsPaginationWhenOverflow(t *testing.T) {
	m := newTestModelWithResults()
	m.view = ViewPreview
	m.selected["cat1"] = true
	m.previewCatID = "cat1"
	m.initializePreviewSections()
	m.expandCurrentSection()
	m.height = 10

	items := make([]types.CleanableItem, 30)
	for i := range items {
		items[i] = types.CleanableItem{Path: fmt.Sprintf("/path/%d", i), Size: 1}
	}
	m.results[0].Items = items

	output := m.viewPreview()

	assert.Contains(t, output, "… [", "overflowed preview should show range indicator")
	assert.Contains(t, output, " / ", "range indicator should include total count")
}

func TestViewPreview_ShowsSectionOverflowIndicator(t *testing.T) {
	m := newTestModel()
	m.view = ViewPreview
	m.height = 16
	for i := 0; i < 8; i++ {
		id := fmt.Sprintf("cat%d", i)
		result := &types.ScanResult{
			Category:       types.Category{ID: id, Name: fmt.Sprintf("Category %d", i), Safety: types.SafetyLevelSafe},
			TotalSize:      int64(100 + i),
			TotalFileCount: 1,
			Items:          []types.CleanableItem{{Path: fmt.Sprintf("/tmp/%d", i), Size: 100}},
		}
		m.results = append(m.results, result)
		m.resultMap[id] = result
		m.selected[id] = true
	}
	m.previewCatID = "cat4"
	m.initializePreviewSections()

	output := m.viewPreview()

	assert.Contains(t, output, "…", "overflowed sections should show ellipsis indicator")
}

func TestViewPreview_NoSelection(t *testing.T) {
	m := newTestModelWithResults()
	m.view = ViewPreview

	output := m.viewPreview()

	assert.Contains(t, output, "No items selected")
}

func TestViewConfirm_ContainsWarning(t *testing.T) {
	m := newTestModelWithResults()
	m.view = ViewConfirm
	m.selected["cat1"] = true

	output := m.viewConfirm()

	assert.Contains(t, output, "Confirm Cleanup")
	assert.Contains(t, output, "Trash")
	assert.Contains(t, output, "Chrome Cache")
}

func TestConfirmDialog_EmptyPermanentItem_DoesNotPromiseTrash(t *testing.T) {
	m := newTestModel()
	addTestSelection(m, types.Category{ID: "trash", Name: "Trash", Method: types.MethodPermanent}, 0)

	output := ansi.Strip(m.confirmDialog())

	assert.Contains(t, output, "Delete Permanently")
	assert.NotContains(t, output, "Move to Trash")
}

func TestConfirmDialog_MixedSelection_SplitsTotals(t *testing.T) {
	m := newTestModel()
	addTestSelection(m, types.Category{ID: "npm", Name: "npm", Method: types.MethodTrash}, 2048)
	addTestSelection(m, types.Category{ID: "docker", Name: "Docker", Method: types.MethodBuiltin}, 1024)

	output := ansi.Strip(m.confirmDialog())

	assert.Regexp(t, `Move to Trash +2 KB`, output)
	assert.Regexp(t, `Delete permanently +1 KB`, output)
	assert.Contains(t, output, "Clean Up")
	assert.Regexp(t, `Docker \(permanent\) +1 KB`, output)
}

func addTestSelection(m *Model, cat types.Category, size int64) {
	r := types.NewScanResult(cat)
	r.Items = []types.CleanableItem{{Path: "/" + cat.ID, Size: size}}
	r.TotalSize = size
	m.results = append(m.results, r)
	m.resultMap[cat.ID] = r
	m.selected[cat.ID] = true
	m.selectedOrder = append(m.selectedOrder, cat.ID)
	m.height = 40
}

func TestViewReport_EmptyPermanentItem_DoesNotSayTrash(t *testing.T) {
	m := newTestModel()
	m.report = &types.Report{Results: []types.CleanResult{
		{Category: types.Category{ID: "trash", Method: types.MethodPermanent}, CleanedItems: 1},
	}}

	output := ansi.Strip(m.viewReport())

	assert.Regexp(t, `Deleted: +0 B`, output)
	assert.NotContains(t, output, "To Trash")
}

func TestView_RendersConfirmOverlay(t *testing.T) {
	m := newTestModelWithResults()
	m.view = ViewConfirm
	m.selected["cat1"] = true

	output := m.View()

	assert.Contains(t, output.Content, "Confirm Cleanup")
}

func TestViewReport_ContainsSummary(t *testing.T) {
	m := newTestModel()
	m.view = ViewReport
	m.report = &types.Report{
		FreedSpace:   1024 * 1024 * 100, // 100 MB
		CleanedItems: 10,
		FailedItems:  2,
	}

	output := m.viewReport()

	assert.Contains(t, output, "Cleanup Complete")
	assert.Contains(t, output, "To Trash:")
	assert.Contains(t, output, "Succeeded:")
	assert.Contains(t, output, "10")
}

// cleanItemDoneMsg handling tests
func TestUpdate_CleanItemDoneMsg_AddsToRecentDeleted(t *testing.T) {
	m := newTestModel()
	m.view = ViewCleaning
	m.cleanProgressChan = make(chan cleanProgressMsg, 1)
	m.cleanItemDoneChan = make(chan cleanItemDoneMsg, 1)
	m.cleanCategoryDoneCh = make(chan cleanCategoryDoneMsg, 1)
	m.cleanDoneChan = make(chan cleanDoneMsg, 1)

	msg := cleanItemDoneMsg{
		path:    "/path/to/file.txt",
		name:    "file.txt",
		size:    1024,
		success: true,
		errMsg:  "",
	}

	m.Update(msg)

	assert.Equal(t, 1, m.recentDeleted.Len())
	items := m.recentDeleted.Items()
	assert.Equal(t, "file.txt", items[0].Name)
	assert.Equal(t, int64(1024), items[0].Size)
	assert.True(t, items[0].Success)
}

func TestUpdate_CleanItemDoneMsg_FailedItem(t *testing.T) {
	m := newTestModel()
	m.view = ViewCleaning
	m.cleanProgressChan = make(chan cleanProgressMsg, 1)
	m.cleanItemDoneChan = make(chan cleanItemDoneMsg, 1)
	m.cleanCategoryDoneCh = make(chan cleanCategoryDoneMsg, 1)
	m.cleanDoneChan = make(chan cleanDoneMsg, 1)

	msg := cleanItemDoneMsg{
		path:    "/path/to/locked.txt",
		name:    "locked.txt",
		size:    512,
		success: false,
		errMsg:  "permission denied",
	}

	m.Update(msg)

	items := m.recentDeleted.Items()
	assert.Equal(t, 1, len(items))
	assert.False(t, items[0].Success)
	assert.Equal(t, "permission denied", items[0].ErrMsg)
}

func TestUpdate_CleanCategoryDoneMsg_RecentDeletedPersists(t *testing.T) {
	m := newTestModel()
	m.view = ViewCleaning
	m.cleanProgressChan = make(chan cleanProgressMsg, 1)
	m.cleanItemDoneChan = make(chan cleanItemDoneMsg, 1)
	m.cleanCategoryDoneCh = make(chan cleanCategoryDoneMsg, 1)
	m.cleanDoneChan = make(chan cleanDoneMsg, 1)

	// Add items to recentDeleted first
	m.recentDeleted.Push(DeletedItemEntry{
		Path:    "/path/to/file1.txt",
		Name:    "file1.txt",
		Size:    1024,
		Success: true,
	})
	m.recentDeleted.Push(DeletedItemEntry{
		Path:    "/path/to/file2.txt",
		Name:    "file2.txt",
		Size:    2048,
		Success: true,
	})

	// Send category done message
	msg := cleanCategoryDoneMsg{
		categoryName: "Test Category",
		freedSpace:   3072,
		cleanedItems: 2,
		errorCount:   0,
	}

	m.Update(msg)

	// recentDeleted should still have the items
	assert.Equal(t, 2, m.recentDeleted.Len(), "recentDeleted should persist after cleanCategoryDoneMsg")
	items := m.recentDeleted.Items()
	assert.Equal(t, "file1.txt", items[0].Name)
	assert.Equal(t, "file2.txt", items[1].Name)
}

func TestUpdate_CleanDoneMsg_ClearsRecentDeleted(t *testing.T) {
	m := newTestModel()
	m.view = ViewCleaning

	// Add items to recentDeleted
	m.recentDeleted.Push(DeletedItemEntry{
		Path:    "/path/to/file.txt",
		Name:    "file.txt",
		Size:    1024,
		Success: true,
	})

	assert.Equal(t, 1, m.recentDeleted.Len(), "should have 1 item before cleanDoneMsg")

	// Send done message
	msg := cleanDoneMsg{
		report: &types.Report{
			FreedSpace:   1024,
			CleanedItems: 1,
			FailedItems:  0,
		},
	}

	m.Update(msg)

	// recentDeleted should be cleared
	assert.Equal(t, 0, m.recentDeleted.Len(), "recentDeleted should be cleared after cleanDoneMsg")
	assert.Equal(t, ViewReport, m.view, "view should change to ViewReport")
}

// Manual item tests
func TestRenderListItem_ManualItemMuted(t *testing.T) {
	m := newTestModelWithManualCategory()

	manualResult := m.results[2]
	assert.Equal(t, types.MethodManual, manualResult.Category.Method)

	nameWidth, sizeWidth, countWidth := m.listColumnWidths()
	output := m.renderListItem(2, manualResult, nameWidth, sizeWidth, countWidth)

	assert.Contains(t, output, "[Manual]")
	assert.Contains(t, output, "Telegram DB")

	mutedCheckbox := m.styles.MutedStyle.Render(" - ")
	assert.Contains(t, output, mutedCheckbox, "manual item checkbox should be rendered with the muted style")

	m.selected[manualResult.Category.ID] = true
	outputSelected := m.renderListItem(2, manualResult, nameWidth, sizeWidth, countWidth)
	assert.NotContains(t, outputSelected, "[✓]", "manual item should never show checked indicator")
}

func TestHandleListKey_ManualNotSelectable(t *testing.T) {
	m := newTestModelWithManualCategory()
	m.cursor = 2 // Manual category (Telegram DB)

	assert.Equal(t, types.MethodManual, m.results[m.cursor].Category.Method)

	m.handleListKey(tea.KeyPressMsg{Code: tea.KeySpace})

	assert.False(t, m.selected["manual-cat"], "manual category should not be selectable via Space key")
}

func TestHandleListKey_SelectAll_ExcludesManual(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	m := newTestModelWithManualCategory()

	m.handleListKey(tea.KeyPressMsg{Code: 'a', Text: "a"})

	assert.True(t, m.selected["cat1"], "non-manual category should be selected")
	assert.True(t, m.selected["cat2"], "non-manual category should be selected")
	assert.True(t, m.selected["cat3"], "non-manual category should be selected")

	assert.False(t, m.selected["manual-cat"], "manual category should be excluded from select all")
}

// Guide popup tests (Manual item)
func TestHandleListKey_ManualSpaceOpensGuide(t *testing.T) {
	m := newTestModelWithManualCategory()
	m.cursor = 2 // Manual category (Telegram DB)

	assert.Equal(t, types.MethodManual, m.results[m.cursor].Category.Method)

	m.handleListKey(tea.KeyPressMsg{Code: tea.KeySpace})

	assert.Equal(t, ViewGuide, m.view, "Space on Manual item should open guide popup")
	assert.NotNil(t, m.guideCategory, "guideCategory should be set")
	assert.Equal(t, "manual-cat", m.guideCategory.ID, "guideCategory should reference the Manual category")
}

func TestHandleGuideKey_EscReturnsToList(t *testing.T) {
	m := newTestModelWithManualCategory()
	m.view = ViewGuide
	m.guideCategory = &m.results[2].Category
	m.guidePathIndex = 1

	m.handleGuideKey(tea.KeyPressMsg{Code: tea.KeyEsc})

	assert.Equal(t, ViewList, m.view, "Esc should return to list view")
	assert.Nil(t, m.guideCategory, "guideCategory should be cleared")
	assert.Equal(t, 0, m.guidePathIndex, "guidePathIndex should be reset")
}

func TestHandleGuideKey_EnterReturnsToList(t *testing.T) {
	m := newTestModelWithManualCategory()
	m.view = ViewGuide
	m.guideCategory = &m.results[2].Category

	m.handleGuideKey(tea.KeyPressMsg{Code: tea.KeyEnter})

	assert.Equal(t, ViewList, m.view, "Enter should return to list view")
	assert.Nil(t, m.guideCategory, "guideCategory should be cleared")
}

func TestHandleGuideKey_SpaceReturnsToList(t *testing.T) {
	m := newTestModelWithManualCategory()
	m.view = ViewGuide
	m.guideCategory = &m.results[2].Category

	m.handleGuideKey(tea.KeyPressMsg{Code: tea.KeySpace})

	assert.Equal(t, ViewList, m.view, "Space should return to list view")
}

func TestViewGuide_EmptyGuideShowsDefaultMessage(t *testing.T) {
	m := newTestModel()
	m.width = 80
	m.height = 24
	m.view = ViewGuide
	m.guideCategory = &types.Category{
		ID:     "test-manual",
		Name:   "Test Manual Item",
		Method: types.MethodManual,
		Guide:  "", // Empty guide
		Paths:  []string{"~/Library/Test"},
	}

	output := m.viewGuide()

	assert.Contains(t, output, "Test Manual Item", "should show category name")
	assert.Contains(t, output, "must be deleted manually", "should show default message when guide is empty")
	assert.Contains(t, output, "~/Library/Test", "should show paths")
}

func TestViewGuide_EmptyNoteHidesSection(t *testing.T) {
	m := newTestModel()
	m.width = 80
	m.height = 24
	m.view = ViewGuide
	m.guideCategory = &types.Category{
		ID:     "test-manual",
		Name:   "Test Manual Item",
		Method: types.MethodManual,
		Note:   "", // Empty note
		Guide:  "Open app and clear data",
	}

	output := m.viewGuide()

	assert.NotContains(t, output, "⚠", "should not show warning icon when note is empty")
	assert.Contains(t, output, "Open app and clear data", "should show guide")
}

func TestViewGuide_EmptyPathsHidesSection(t *testing.T) {
	m := newTestModel()
	m.width = 80
	m.height = 24
	m.view = ViewGuide
	m.guideCategory = &types.Category{
		ID:     "test-manual",
		Name:   "Test Manual Item",
		Method: types.MethodManual,
		Guide:  "Open app settings",
		Paths:  []string{}, // Empty paths
	}

	output := m.viewGuide()

	assert.NotContains(t, output, "Paths:", "should not show Paths section when empty")
	assert.Contains(t, output, "Open app settings", "should show guide")
}

func TestHandleGuideKey_PathNavigation(t *testing.T) {
	m := newTestModel()
	m.view = ViewGuide
	m.guideCategory = &types.Category{
		ID:    "test-manual",
		Name:  "Test Item",
		Paths: []string{"~/path1", "~/path2", "~/path3"},
	}
	m.guidePathIndex = 0

	m.handleGuideKey(tea.KeyPressMsg{Code: tea.KeyDown})
	assert.Equal(t, 1, m.guidePathIndex, "down should increase path index")

	m.handleGuideKey(tea.KeyPressMsg{Code: tea.KeyDown})
	assert.Equal(t, 2, m.guidePathIndex, "down should increase path index")

	m.handleGuideKey(tea.KeyPressMsg{Code: tea.KeyDown})
	assert.Equal(t, 2, m.guidePathIndex, "should not exceed paths length")

	m.handleGuideKey(tea.KeyPressMsg{Code: tea.KeyUp})
	assert.Equal(t, 1, m.guidePathIndex, "up should decrease path index")

	m.guidePathIndex = 0
	m.handleGuideKey(tea.KeyPressMsg{Code: tea.KeyUp})
	assert.Equal(t, 0, m.guidePathIndex, "should not go below 0")
}

func newTestModelWithFilter() *Model {
	m := newTestModel()
	ti := textinput.New()
	ti.Placeholder = "Search..."
	m.filterInput = ti
	m.filterState = FilterTyping
	return m
}

func TestHandleFilterTypingKey_EnterAppliesFilter(t *testing.T) {
	m := newTestModelWithFilter()
	m.filterInput.SetValue("chrome")
	m.previewItemIndex = 5
	m.previewScroll = 10

	m.handleFilterTypingKey(tea.KeyPressMsg{Code: tea.KeyEnter})

	assert.Equal(t, FilterApplied, m.filterState)
	assert.Equal(t, "chrome", m.filterText)
	assert.Equal(t, 0, m.previewItemIndex)
	assert.Equal(t, 0, m.previewScroll)
}

func TestHandleFilterTypingKey_EscCancelsFilter(t *testing.T) {
	m := newTestModelWithFilter()
	m.filterInput.SetValue("test")

	m.handleFilterTypingKey(tea.KeyPressMsg{Code: tea.KeyEsc})

	assert.Equal(t, FilterNone, m.filterState)
	assert.Equal(t, "", m.filterText)
}

func TestHandleFilterTypingKey_CtrlCQuits(t *testing.T) {
	m := newTestModelWithFilter()

	_, cmd := m.handleFilterTypingKey(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})

	require.NotNil(t, cmd)
	msg := cmd()
	assert.IsType(t, tea.QuitMsg{}, msg)
}

func TestHandleFilterTypingKey_RegularKeyResetsScroll(t *testing.T) {
	m := newTestModelWithFilter()
	m.previewItemIndex = 5
	m.previewScroll = 10

	m.handleFilterTypingKey(tea.KeyPressMsg{Code: 'a', Text: "a"})

	assert.Equal(t, 0, m.previewItemIndex)
	assert.Equal(t, 0, m.previewScroll)
}

func TestHandleConfirmKey_EnterStartsCleaningWhenDeleteSelected(t *testing.T) {
	m := newTestModelWithResults()
	m.view = ViewConfirm
	m.confirmChoice = confirmDelete
	beforeTime := time.Now()

	_, cmd := m.handleConfirmKey(tea.KeyPressMsg{Code: tea.KeyEnter})

	assert.Equal(t, ViewCleaning, m.view)
	assert.False(t, m.startTime.IsZero())
	assert.True(t, m.startTime.After(beforeTime) || m.startTime.Equal(beforeTime))
	assert.NotNil(t, cmd)
}

func TestHandleConfirmKey_EnterCancelsWhenCancelSelected(t *testing.T) {
	m := newTestModelWithResults()
	m.view = ViewConfirm
	m.confirmChoice = confirmCancel

	m.handleConfirmKey(tea.KeyPressMsg{Code: tea.KeyEnter})

	assert.Equal(t, ViewPreview, m.view)
}

func TestHandleConfirmKey_EscReturnsToPreview(t *testing.T) {
	m := newTestModelWithResults()
	m.view = ViewConfirm

	m.handleConfirmKey(tea.KeyPressMsg{Code: tea.KeyEsc})

	assert.Equal(t, ViewPreview, m.view)
}

func TestHandleConfirmKey_ScrollAdjusts(t *testing.T) {
	m := newTestModelWithResults()
	m.view = ViewConfirm
	m.selected["cat1"] = true
	m.selected["cat2"] = true
	m.confirmScroll = 1

	m.handleConfirmKey(tea.KeyPressMsg{Code: tea.KeyUp})
	assert.Equal(t, 0, m.confirmScroll)

	m.handleConfirmKey(tea.KeyPressMsg{Code: tea.KeyDown})
	assert.Equal(t, 1, m.confirmScroll)
}

func TestHandleConfirmKey_LeftSelectsCancel(t *testing.T) {
	m := newTestModelWithResults()
	m.view = ViewConfirm
	m.confirmChoice = confirmDelete

	m.handleConfirmKey(tea.KeyPressMsg{Code: tea.KeyLeft})

	assert.Equal(t, confirmCancel, m.confirmChoice)
}

func TestHandleConfirmKey_RightSelectsDelete(t *testing.T) {
	m := newTestModelWithResults()
	m.view = ViewConfirm
	m.confirmChoice = confirmCancel

	m.handleConfirmKey(tea.KeyPressMsg{Code: tea.KeyRight})

	assert.Equal(t, confirmDelete, m.confirmChoice)
}

func TestHandleConfirmKey_TabTogglesChoice(t *testing.T) {
	m := newTestModelWithResults()
	m.view = ViewConfirm
	m.confirmChoice = confirmCancel

	m.handleConfirmKey(tea.KeyPressMsg{Code: tea.KeyTab})

	assert.Equal(t, confirmDelete, m.confirmChoice)
}

func TestHandleConfirmKey_ShiftTabTogglesChoice(t *testing.T) {
	m := newTestModelWithResults()
	m.view = ViewConfirm
	m.confirmChoice = confirmDelete

	m.handleConfirmKey(tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})

	assert.Equal(t, confirmCancel, m.confirmChoice)
}

func TestHandleConfirmKey_HomeEndScrollsToBounds(t *testing.T) {
	m := newTestModelWithResults()
	m.view = ViewConfirm
	m.selected["cat1"] = true
	m.selected["cat2"] = true
	m.selected["cat3"] = true
	m.confirmScroll = 2

	m.handleConfirmKey(tea.KeyPressMsg{Code: tea.KeyHome})
	assert.Equal(t, 0, m.confirmScroll)

	m.handleConfirmKey(tea.KeyPressMsg{Code: tea.KeyEnd})
	assert.Equal(t, 2, m.confirmScroll)
}

func TestHandleConfirmKey_PageScrollClamps(t *testing.T) {
	m := newTestModelWithResults()
	m.view = ViewConfirm
	m.height = 12
	m.selected["cat1"] = true
	m.selected["cat2"] = true
	m.selected["cat3"] = true

	m.handleConfirmKey(tea.KeyPressMsg{Code: tea.KeyPgDown})
	assert.Equal(t, 2, m.confirmScroll)

	m.handleConfirmKey(tea.KeyPressMsg{Code: tea.KeyPgUp})
	assert.Equal(t, 0, m.confirmScroll)
}

func TestSetConfirmScroll_ClampsAboveMax(t *testing.T) {
	m := newTestModelWithResults()
	m.selected["cat1"] = true
	m.selected["cat2"] = true

	m.setConfirmScroll(10)

	assert.Equal(t, 1, m.confirmScroll)
}

func TestSetConfirmScroll_ClampsBelowZero(t *testing.T) {
	m := newTestModelWithResults()
	m.selected["cat1"] = true
	m.selected["cat2"] = true

	m.setConfirmScroll(-1)

	assert.Equal(t, 0, m.confirmScroll)
}

func TestSetConfirmScroll_NoSelectionStaysZero(t *testing.T) {
	m := newTestModelWithResults()

	m.setConfirmScroll(5)

	assert.Equal(t, 0, m.confirmScroll)
}

func newTestModelForPreview() *Model {
	m := newTestModelWithResults()
	m.view = ViewPreview
	m.previewCatID = "cat1"
	m.selected["cat1"] = true
	m.selected["cat2"] = true
	m.initializePreviewSections()
	m.expandCurrentSection()
	m.previewItemIndex = 0
	return m
}

func TestHandlePreviewKey_CursorUpDecreases(t *testing.T) {
	m := newTestModelForPreview()
	m.previewItemIndex = 1

	m.handlePreviewKey(tea.KeyPressMsg{Code: tea.KeyUp})

	assert.Equal(t, 0, m.previewItemIndex)
}

func TestHandlePreviewKey_CursorUpMovesToSectionHeader(t *testing.T) {
	m := newTestModelForPreview()
	m.previewItemIndex = 0

	m.handlePreviewKey(tea.KeyPressMsg{Code: tea.KeyUp})

	assert.Equal(t, -1, m.previewItemIndex)
}

func TestHandlePreviewKey_CursorDownFromSectionMovesToFirstItem(t *testing.T) {
	m := newTestModelForPreview()
	m.previewItemIndex = -1

	m.handlePreviewKey(tea.KeyPressMsg{Code: tea.KeyDown})

	assert.Equal(t, 0, m.previewItemIndex)
}

func TestHandlePreviewKey_CursorDownIncreases(t *testing.T) {
	m := newTestModelForPreview()
	m.previewItemIndex = 0

	m.handlePreviewKey(tea.KeyPressMsg{Code: tea.KeyDown})

	assert.Equal(t, 1, m.previewItemIndex)
}

func TestHandlePreviewKey_CursorDownIgnoresEmptyItems(t *testing.T) {
	m := newTestModelForPreview()
	m.previewItemIndex = 0
	r := m.getPreviewCatResult()
	require.NotNil(t, r)
	r.Items = nil

	m.handlePreviewKey(tea.KeyPressMsg{Code: tea.KeyDown})

	assert.Equal(t, -1, m.previewItemIndex)
	assert.Equal(t, 0, m.previewScroll)
}

func TestHandleDrillDownKey_DownIgnoresEmptyItems(t *testing.T) {
	m := newTestModelForPreview()
	m.drillDownStack = append(m.drillDownStack, drillDownState{
		path:   "/test/path",
		items:  []types.CleanableItem{},
		cursor: 0,
		scroll: 0,
	})

	m.handleDrillDownKey(tea.KeyPressMsg{Code: tea.KeyDown})

	assert.Equal(t, 0, m.drillDownStack[0].cursor)
	assert.Equal(t, 0, m.drillDownStack[0].scroll)
}

func TestHandlePreviewKey_SortToggle(t *testing.T) {
	m := newTestModelForPreview()
	m.previewItemIndex = 5
	m.previewScroll = 10
	initialSort := m.sortOrder
	expectedSort := initialSort.Next()

	m.handlePreviewKey(tea.KeyPressMsg{Code: 's', Text: "s"})

	assert.Equal(t, expectedSort, m.sortOrder)
	assert.Equal(t, 0, m.previewItemIndex)
	assert.Equal(t, 0, m.previewScroll)
}

func TestHandlePreviewKey_HomeGoesToFirst(t *testing.T) {
	m := newTestModelForPreview()
	m.previewItemIndex = 1
	m.previewScroll = 5

	m.handlePreviewKey(tea.KeyPressMsg{Code: tea.KeyHome})

	assert.Equal(t, 0, m.previewItemIndex)
	assert.Equal(t, 0, m.previewScroll)
}

func TestHandlePreviewKey_EndGoesToLast(t *testing.T) {
	m := newTestModelForPreview()
	m.previewItemIndex = 0

	m.handlePreviewKey(tea.KeyPressMsg{Code: tea.KeyEnd})

	assert.Equal(t, 1, m.previewItemIndex)
}

func TestHandlePreviewKey_SlashEntersSearchMode(t *testing.T) {
	m := newTestModelForPreview()
	ti := textinput.New()
	m.filterInput = ti

	m.handlePreviewKey(tea.KeyPressMsg{Code: '/', Text: "/"})

	assert.Equal(t, FilterTyping, m.filterState)
}

func TestHandlePreviewKey_EscClearsAppliedFilter(t *testing.T) {
	m := newTestModelForPreview()
	m.filterState = FilterApplied
	m.filterText = "test"

	m.handlePreviewKey(tea.KeyPressMsg{Code: tea.KeyEsc})

	assert.Equal(t, FilterNone, m.filterState)
	assert.Equal(t, "", m.filterText)
	assert.Equal(t, ViewPreview, m.view)
}

func TestHandlePreviewKey_EscReturnsToListWhenNoFilter(t *testing.T) {
	m := newTestModelForPreview()
	m.filterState = FilterNone

	m.handlePreviewKey(tea.KeyPressMsg{Code: tea.KeyEsc})

	assert.Equal(t, ViewList, m.view)
}

func TestHandlePreviewKey_YEntersConfirm(t *testing.T) {
	m := newTestModelForPreview()

	m.handlePreviewKey(tea.KeyPressMsg{Code: 'y', Text: "y"})

	assert.Equal(t, ViewConfirm, m.view)
}

func TestHandleDrillDownKey_EscPopsStack(t *testing.T) {
	m := newTestModelForPreview()
	m.drillDownStack = append(m.drillDownStack, drillDownState{
		path:   "/test/path",
		items:  []types.CleanableItem{{Path: "/test/path/a"}},
		cursor: 0,
	})

	m.handleDrillDownKey(tea.KeyPressMsg{Code: tea.KeyEsc})

	assert.Empty(t, m.drillDownStack)
}

func TestHandleDrillDownKey_CursorNavigation(t *testing.T) {
	m := newTestModelForPreview()
	m.drillDownStack = append(m.drillDownStack, drillDownState{
		path:   "/test/path",
		items:  []types.CleanableItem{{Path: "/a"}, {Path: "/b"}, {Path: "/c"}},
		cursor: 0,
	})

	m.handleDrillDownKey(tea.KeyPressMsg{Code: tea.KeyDown})
	assert.Equal(t, 1, m.drillDownStack[0].cursor)

	m.handleDrillDownKey(tea.KeyPressMsg{Code: tea.KeyUp})
	assert.Equal(t, 0, m.drillDownStack[0].cursor)
}

func TestHandleConfirmKey_CtrlCQuits(t *testing.T) {
	m := newTestModelWithResults()
	m.view = ViewConfirm

	_, cmd := m.handleConfirmKey(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})

	require.NotNil(t, cmd)
	msg := cmd()
	assert.IsType(t, tea.QuitMsg{}, msg)
}

func TestHandleConfirmKey_QQuits(t *testing.T) {
	m := newTestModelWithResults()
	m.view = ViewConfirm

	_, cmd := m.handleConfirmKey(tea.KeyPressMsg{Code: 'q', Text: "q"})

	require.NotNil(t, cmd)
	msg := cmd()
	assert.IsType(t, tea.QuitMsg{}, msg)
}

func TestHandlePreviewKey_LeftCollapsesSection(t *testing.T) {
	m := newTestModelForPreview()
	m.expandCurrentSection()

	m.handlePreviewKey(tea.KeyPressMsg{Code: tea.KeyLeft})

	assert.True(t, m.isSectionCollapsed("cat1"))
}

func TestHandlePreviewKey_RightExpandsSection(t *testing.T) {
	m := newTestModelForPreview()
	m.collapseCurrentSection()

	m.handlePreviewKey(tea.KeyPressMsg{Code: tea.KeyRight})

	assert.False(t, m.isSectionCollapsed("cat1"))
}

func TestHandlePreviewKey_TabSwitchesToNextSection(t *testing.T) {
	m := newTestModelForPreview()
	m.previewItemIndex = 5
	m.previewScroll = 10
	m.filterState = FilterApplied
	m.filterText = "test"

	m.handlePreviewKey(tea.KeyPressMsg{Code: tea.KeyTab})

	assert.Equal(t, "cat2", m.previewCatID)
	assert.Equal(t, -1, m.previewItemIndex)
	assert.Equal(t, 0, m.previewScroll)
	assert.Equal(t, FilterNone, m.filterState, "section switch should clear active filter")
	assert.Equal(t, "", m.filterText)
	assert.True(t, m.isSectionCollapsed("cat2"), "new section should stay collapsed until explicitly expanded")
}

func TestHandlePreviewKey_ShiftTabSwitchesToPrevSection(t *testing.T) {
	m := newTestModelForPreview()
	m.previewCatID = "cat2"
	m.expandCurrentSection()

	m.handlePreviewKey(tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})

	assert.Equal(t, "cat1", m.previewCatID)
}

func TestHandlePreviewKey_SpaceTogglesExclusion(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	m := newTestModelForPreview()
	m.excluded = make(map[string]map[string]bool)
	itemPath := m.results[0].Items[0].Path

	m.handlePreviewKey(tea.KeyPressMsg{Code: tea.KeySpace})

	assert.True(t, m.excluded["cat1"][itemPath])
}

func TestHandlePreviewKey_SpaceSkipsLockedItem(t *testing.T) {
	m := newTestModelForPreview()
	item := &m.results[0].Items[0]
	item.Status = types.ItemStatusProcessLocked

	m.handlePreviewKey(tea.KeyPressMsg{Code: tea.KeySpace})

	assert.False(t, m.isExcluded("cat1", item.Path))
	assert.Equal(t, lockedItemStatusMessage, m.statusMessage)
}

func TestHandlePreviewKey_SpaceAtCollapsedSectionExpandsSection(t *testing.T) {
	m := newTestModelForPreview()
	m.collapseCurrentSection()

	m.handlePreviewKey(tea.KeyPressMsg{Code: tea.KeySpace})

	assert.False(t, m.isSectionCollapsed("cat1"))
}

func TestHandlePreviewKey_SpaceAtSectionFocusCollapsesSection(t *testing.T) {
	m := newTestModelForPreview()
	m.previewItemIndex = -1
	m.expandCurrentSection()

	m.handlePreviewKey(tea.KeyPressMsg{Code: tea.KeySpace})

	assert.True(t, m.isSectionCollapsed("cat1"))
}

func TestHandlePreviewKey_EnterAtSectionFocusTogglesSection(t *testing.T) {
	m := newTestModelForPreview()
	m.previewItemIndex = -1
	m.expandCurrentSection()

	m.handlePreviewKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	assert.True(t, m.isSectionCollapsed("cat1"))

	m.handlePreviewKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	assert.False(t, m.isSectionCollapsed("cat1"))
}

func TestHandlePreviewKey_EnterDrillsDownOnDirectory(t *testing.T) {
	m := newTestModelForPreview()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "file.txt"), []byte("x"), 0o644))
	m.results[0].Items = []types.CleanableItem{
		{Path: dir, DisplayName: "test-dir", IsDirectory: true, Size: 1},
	}
	m.previewItemIndex = 0

	_, cmd := m.handlePreviewKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	require.NotNil(t, cmd)
	m.Update(cmd())

	require.Len(t, m.drillDownStack, 1)
	assert.Equal(t, dir, m.drillDownStack[0].path)
	assert.NotEmpty(t, m.drillDownStack[0].items)
}

func TestHandlePreviewKey_EnterOnFileDoesNotDrillDown(t *testing.T) {
	m := newTestModelForPreview()
	m.previewItemIndex = 0

	m.handlePreviewKey(tea.KeyPressMsg{Code: tea.KeyEnter})

	assert.Empty(t, m.drillDownStack)
}

func TestHandlePreviewKey_MoveShowsLockedStatusMessage(t *testing.T) {
	m := newTestModelForPreview()
	m.results[0].Items[0].Status = types.ItemStatusProcessLocked
	m.previewItemIndex = -1

	m.handlePreviewKey(tea.KeyPressMsg{Code: tea.KeyDown})

	assert.Equal(t, lockedItemStatusMessage, m.statusMessage)
}

func TestHandlePreviewKey_SpaceClearsLockedStatusMessage(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	m := newTestModelForPreview()
	m.statusMessage = lockedItemStatusMessage
	itemPath := m.results[0].Items[0].Path

	m.handlePreviewKey(tea.KeyPressMsg{Code: tea.KeySpace})

	assert.True(t, m.isExcluded("cat1", itemPath))
	assert.Empty(t, m.statusMessage)
}

func TestHandlePreviewKey_MoveClearsLockedStatusMessage(t *testing.T) {
	m := newTestModelForPreview()
	m.statusMessage = lockedItemStatusMessage

	m.handlePreviewKey(tea.KeyPressMsg{Code: tea.KeyDown})

	assert.Empty(t, m.statusMessage)
}

func TestHandlePreviewKey_HomeClearsLockedStatusMessage(t *testing.T) {
	m := newTestModelForPreview()
	m.statusMessage = lockedItemStatusMessage
	m.previewItemIndex = 1

	m.handlePreviewKey(tea.KeyPressMsg{Code: tea.KeyHome})

	assert.Empty(t, m.statusMessage)
}

func TestHandlePreviewKey_PageDown(t *testing.T) {
	m := newTestModelForPreview()
	m.height = 20
	m.previewItemIndex = 0

	m.handlePreviewKey(tea.KeyPressMsg{Code: tea.KeyPgDown})

	assert.True(t, m.previewCatID != "cat1" || m.previewItemIndex > 0, "page down should move to a later position")
}

func TestHandlePreviewKey_PageUp(t *testing.T) {
	m := newTestModelForPreview()
	m.previewItemIndex = 1

	m.handlePreviewKey(tea.KeyPressMsg{Code: tea.KeyPgUp})

	assert.LessOrEqual(t, m.previewItemIndex, 0)
}

func TestHandlePreviewKey_ShiftPageDown(t *testing.T) {
	m := newTestModelForPreview()
	m.previewItemIndex = 0

	m.handlePreviewKey(tea.KeyPressMsg{Code: 'J', Text: "J"})

	assert.True(t, m.previewCatID != "cat1" || m.previewItemIndex > 0)
}

func TestHandlePreviewKey_ShiftPageUp(t *testing.T) {
	m := newTestModelForPreview()
	m.previewItemIndex = 1

	m.handlePreviewKey(tea.KeyPressMsg{Code: 'K', Text: "K"})

	assert.LessOrEqual(t, m.previewItemIndex, 0)
}

func TestHandlePreviewKey_AIncludesAll(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	m := newTestModelForPreview()
	m.excluded = map[string]map[string]bool{
		"cat1": {"/path/1": true, "/path/2": true},
	}

	m.handlePreviewKey(tea.KeyPressMsg{Code: 'a', Text: "a"})

	assert.Empty(t, m.excluded["cat1"])
}

func TestHandlePreviewKey_DExcludesAll(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	m := newTestModelForPreview()
	m.excluded = make(map[string]map[string]bool)

	m.handlePreviewKey(tea.KeyPressMsg{Code: 'd', Text: "d"})

	assert.NotEmpty(t, m.excluded["cat1"])
}

func TestHandleDrillDownKey_BackspacePopsStack(t *testing.T) {
	m := newTestModelForPreview()
	m.drillDownStack = append(m.drillDownStack, drillDownState{
		path:   "/test/path",
		items:  []types.CleanableItem{{Path: "/a"}},
		cursor: 0,
	})

	m.handleDrillDownKey(tea.KeyPressMsg{Code: tea.KeyBackspace})

	assert.Empty(t, m.drillDownStack)
}

func TestHandleDrillDownKey_HomeGoesToFirst(t *testing.T) {
	m := newTestModelForPreview()
	m.drillDownStack = append(m.drillDownStack, drillDownState{
		path:   "/test/path",
		items:  []types.CleanableItem{{Path: "/a"}, {Path: "/b"}, {Path: "/c"}},
		cursor: 2,
	})

	m.handleDrillDownKey(tea.KeyPressMsg{Code: tea.KeyHome})

	assert.Equal(t, 0, m.drillDownStack[0].cursor)
}

func TestHandleDrillDownKey_EndGoesToLast(t *testing.T) {
	m := newTestModelForPreview()
	m.drillDownStack = append(m.drillDownStack, drillDownState{
		path:   "/test/path",
		items:  []types.CleanableItem{{Path: "/a"}, {Path: "/b"}, {Path: "/c"}},
		cursor: 0,
	})

	m.handleDrillDownKey(tea.KeyPressMsg{Code: tea.KeyEnd})

	assert.Equal(t, 2, m.drillDownStack[0].cursor)
}

func TestHandleDrillDownKey_SortToggle(t *testing.T) {
	m := newTestModelForPreview()
	m.drillDownStack = append(m.drillDownStack, drillDownState{
		path:   "/test/path",
		items:  []types.CleanableItem{{Path: "/a"}},
		cursor: 0,
	})
	initialSort := m.sortOrder
	expectedSort := initialSort.Next()

	m.handleDrillDownKey(tea.KeyPressMsg{Code: 's', Text: "s"})

	assert.Equal(t, expectedSort, m.sortOrder)
}

func TestEnsurePreviewCategory_EmptyClearsCurrentID(t *testing.T) {
	m := newTestModelWithResults()
	m.previewCatID = "cat1"

	m.ensurePreviewCategory(nil)

	assert.Equal(t, "", m.previewCatID)
}

func TestIsSectionCollapsed_MissingEntryFollowsCurrentCategory(t *testing.T) {
	m := newTestModelWithResults()
	m.previewCatID = "cat1"
	m.previewCollapsed = map[string]bool{}

	assert.False(t, m.isSectionCollapsed("cat1"))
	assert.True(t, m.isSectionCollapsed("cat2"))
}

func TestCollapseCurrentSection_NoCurrentCategoryNoop(t *testing.T) {
	m := newTestModel()
	m.previewItemIndex = 3
	m.previewScroll = 4

	m.collapseCurrentSection()

	assert.Nil(t, m.previewCollapsed)
	assert.Equal(t, 3, m.previewItemIndex)
	assert.Equal(t, 4, m.previewScroll)
}

func TestExpandCurrentSection_InitializesCollapseMap(t *testing.T) {
	m := newTestModel()
	m.previewCatID = "cat1"

	m.expandCurrentSection()

	require.NotNil(t, m.previewCollapsed)
	assert.False(t, m.previewCollapsed["cat1"])
}

func TestToggleCurrentSection_NoCurrentCategoryNoop(t *testing.T) {
	m := newTestModel()

	m.toggleCurrentSection()

	assert.Nil(t, m.previewCollapsed)
}

func TestMovePreviewSection_NoSelectionOrZeroDelta(t *testing.T) {
	m := newTestModel()
	assert.False(t, m.movePreviewSection(1))

	m2 := newTestModelWithResults()
	m2.addSelected("cat1")
	m2.previewCatID = "cat1"
	assert.False(t, m2.movePreviewSection(0))
}

func TestMovePreviewSection_BoundaryNoop(t *testing.T) {
	m := newTestModelWithResults()
	m.addSelected("cat1")
	m.addSelected("cat2")
	m.previewCatID = "cat2"

	moved := m.movePreviewSection(1)

	assert.False(t, moved)
	assert.Equal(t, "cat2", m.previewCatID)
}

func TestMovePreviewSection_CurrentMissingStartsFromFirst(t *testing.T) {
	m := newTestModelWithResults()
	m.addSelected("cat1")
	m.addSelected("cat2")
	m.previewCatID = "missing"

	moved := m.movePreviewSection(1)

	assert.True(t, moved)
	assert.Equal(t, "cat2", m.previewCatID)
	assert.Equal(t, -1, m.previewItemIndex)
}

func TestGetCurrentPreviewItem_CollapsedOrOutOfRangeReturnsNil(t *testing.T) {
	m := newTestModelForPreview()

	m.collapseCurrentSection()
	assert.Nil(t, m.getCurrentPreviewItem())

	m.expandCurrentSection()
	m.previewItemIndex = 99
	assert.Nil(t, m.getCurrentPreviewItem())
}

func TestNormalizePreviewCursorState_NoSelection(t *testing.T) {
	m := newTestModel()

	section, count, ok := m.normalizePreviewCursorState(nil)

	assert.False(t, ok)
	assert.Equal(t, 0, section)
	assert.Equal(t, 0, count)
}

func TestNormalizePreviewCursorState_CurrentMissingAndIndexClamped(t *testing.T) {
	m := newTestModelWithResults()
	m.addSelected("cat1")
	m.addSelected("cat2")
	selected := m.getSelectedResults()
	m.previewCatID = "missing"
	m.previewItemIndex = 99

	section, count, ok := m.normalizePreviewCursorState(selected)

	assert.True(t, ok)
	assert.Equal(t, 0, section)
	assert.Equal(t, 2, count)
	assert.Equal(t, "cat1", m.previewCatID)
	assert.Equal(t, 1, m.previewItemIndex)
}

func TestNormalizePreviewCursorState_NegativeIndexAndZeroItemsBecomeSectionFocus(t *testing.T) {
	m := newTestModelWithResults()
	m.addSelected("cat1")
	selected := m.getSelectedResults()
	m.previewCatID = "cat1"
	m.previewItemIndex = -9
	m.resultMap["cat1"].Items = nil

	_, _, ok := m.normalizePreviewCursorState(selected)

	assert.True(t, ok)
	assert.Equal(t, -1, m.previewItemIndex)
}

func TestMovePreviewForward_StopsAtLastSection(t *testing.T) {
	m := newTestModelWithResults()
	m.addSelected("cat1")
	m.addSelected("cat2")
	selected := m.getSelectedResults()

	m.previewCatID = "cat2"
	m.previewCollapsed = map[string]bool{"cat1": true, "cat2": true}
	m.previewItemIndex = -1
	assert.False(t, m.movePreviewForward(selected, 1, 0))

	m.previewCollapsed["cat2"] = false
	m.previewItemIndex = 0
	assert.False(t, m.movePreviewForward(selected, 1, 1))
}

func TestMovePreviewBackward_JumpsToPreviousExpandedSectionLastItem(t *testing.T) {
	m := newTestModelWithResults()
	m.addSelected("cat1")
	m.addSelected("cat2")
	selected := m.getSelectedResults()

	m.previewCollapsed = map[string]bool{"cat1": false, "cat2": false}
	m.previewCatID = "cat2"
	m.previewItemIndex = -1

	moved := m.movePreviewBackward(selected, 1)

	assert.True(t, moved)
	assert.Equal(t, "cat1", m.previewCatID)
	assert.Equal(t, 1, m.previewItemIndex)
}

func TestMovePreviewBackward_PreviousCollapsedKeepsSectionFocus(t *testing.T) {
	m := newTestModelWithResults()
	m.addSelected("cat1")
	m.addSelected("cat2")
	selected := m.getSelectedResults()

	m.previewCollapsed = map[string]bool{"cat1": true, "cat2": false}
	m.previewCatID = "cat2"
	m.previewItemIndex = -1

	moved := m.movePreviewBackward(selected, 1)

	assert.True(t, moved)
	assert.Equal(t, "cat1", m.previewCatID)
	assert.Equal(t, -1, m.previewItemIndex)
}

func TestJumpToPreviewSection_InvalidIndexNoop(t *testing.T) {
	m := newTestModelWithResults()
	m.addSelected("cat1")
	selected := m.getSelectedResults()
	m.previewCatID = "cat1"
	m.previewItemIndex = 0

	m.jumpToPreviewSection(selected, -1)
	assert.Equal(t, "cat1", m.previewCatID)
	assert.Equal(t, 0, m.previewItemIndex)

	m.jumpToPreviewSection(selected, 10)
	assert.Equal(t, "cat1", m.previewCatID)
	assert.Equal(t, 0, m.previewItemIndex)
}

func TestResetForRescan_ResetsPreviewState(t *testing.T) {
	m := newTestModelWithResults()
	m.view = ViewPreview
	m.addSelected("cat1")
	m.excluded["cat1"] = map[string]bool{"/path/1": true}
	m.cursor = 2
	m.scroll = 3
	m.previewCatID = "cat1"
	m.previewCollapsed = map[string]bool{"cat1": true}
	m.reportScroll = 4
	m.reportLines = []string{"line"}
	m.scanning = false

	m.resetForRescan()

	assert.Equal(t, ViewList, m.view)
	assert.Empty(t, m.selected)
	assert.Empty(t, m.selectedOrder)
	assert.Empty(t, m.excluded)
	assert.Equal(t, 0, m.cursor)
	assert.Equal(t, 0, m.scroll)
	assert.Equal(t, "", m.previewCatID)
	assert.Empty(t, m.previewCollapsed)
	assert.Equal(t, 0, m.reportScroll)
	assert.Nil(t, m.reportLines)
	assert.True(t, m.scanning)
}

func TestHandlePreviewKey_HomeOnCollapsedSectionResetsHeaderFocus(t *testing.T) {
	m := newTestModelForPreview()
	m.collapseCurrentSection()
	m.previewItemIndex = 1
	m.previewScroll = 7
	m.statusMessage = lockedItemStatusMessage

	m.handlePreviewKey(tea.KeyPressMsg{Code: tea.KeyHome})

	assert.Equal(t, -1, m.previewItemIndex)
	assert.Equal(t, 0, m.previewScroll)
	assert.Empty(t, m.statusMessage)
}

func TestHandlePreviewKey_EndOnExpandedEmptySectionResetsHeaderFocus(t *testing.T) {
	m := newTestModelForPreview()
	m.expandCurrentSection()
	m.resultMap["cat1"].Items = nil
	m.previewItemIndex = 1
	m.previewScroll = 3

	m.handlePreviewKey(tea.KeyPressMsg{Code: tea.KeyEnd})

	assert.Equal(t, -1, m.previewItemIndex)
	assert.Equal(t, 0, m.previewScroll)
}

func TestViewPreview_ShowsSectionColumnsHeader(t *testing.T) {
	m := newTestModelForPreview()

	output := m.viewPreview()

	assert.Contains(t, output, "Section")
	assert.Contains(t, output, "Risk/Mode")
	assert.Contains(t, output, "Files")
}

func TestViewPreview_FilterTypingShowsSearchAndFilter(t *testing.T) {
	m := newTestModelForPreview()
	ti := textinput.New()
	ti.SetValue("path")
	m.filterInput = ti
	m.filterState = FilterTyping

	output := m.viewPreview()

	assert.Contains(t, output, "Search:")
	assert.Contains(t, output, `Filter: "path"`)
}

func TestViewPreview_ExpandedEmptySectionShowsNoItems(t *testing.T) {
	m := newTestModelForPreview()
	m.resultMap["cat1"].Items = nil
	m.expandCurrentSection()

	output := m.viewPreview()

	assert.Contains(t, output, "(no items)")
}

func TestRenderSectionLine_RiskyManualBadge(t *testing.T) {
	m := newTestModel()
	m.width = 120
	m.previewCatID = "manual"
	r := &types.ScanResult{
		Category: types.Category{
			ID:     "manual",
			Name:   "Telegram",
			Safety: types.SafetyLevelRisky,
			Method: types.MethodManual,
		},
		Items:          []types.CleanableItem{{Path: "/tmp/telegram", Size: 10}},
		TotalFileCount: 1,
	}

	line := m.renderSectionLine(r, true, true)

	assert.Contains(t, line, "[Risky]")
	assert.Contains(t, line, "[Manual]")
}

func TestRenderPreviewItemLine_ExcludedDirectoryAndCurrentItem(t *testing.T) {
	m := newTestModel()
	m.excluded["cat1"] = map[string]bool{"/tmp/dir": true}
	now := time.Now()

	lineExcluded := m.renderPreviewItemLine("cat1", types.CleanableItem{
		Path:        "/tmp/dir",
		Name:        "dir",
		IsDirectory: true,
		Size:        42,
		ModifiedAt:  now,
	}, false, 24, 8, 6)

	lineCurrent := m.renderPreviewItemLine("cat1", types.CleanableItem{
		Path:       "/tmp/file",
		Name:       "file",
		Size:       21,
		ModifiedAt: now,
	}, true, 24, 8, 6)

	assert.Contains(t, lineExcluded, "[ ]")
	assert.Contains(t, lineExcluded, ">")
	assert.Contains(t, lineCurrent, "[x]")
	assert.Contains(t, lineCurrent, "/tmp/file")
}

func TestExpandCurrentSection_NoCurrentCategoryNoop(t *testing.T) {
	m := newTestModel()

	m.expandCurrentSection()

	assert.Nil(t, m.previewCollapsed)
}

func TestCollapseCurrentSection_InitializesCollapseMap(t *testing.T) {
	m := newTestModel()
	m.previewCatID = "cat1"
	m.previewItemIndex = 2
	m.previewScroll = 5

	m.collapseCurrentSection()

	require.NotNil(t, m.previewCollapsed)
	assert.True(t, m.previewCollapsed["cat1"])
	assert.Equal(t, -1, m.previewItemIndex)
	assert.Equal(t, 0, m.previewScroll)
}

func TestMovePreviewCursorStep_NoSelectionReturnsFalse(t *testing.T) {
	m := newTestModel()

	moved := m.movePreviewCursorStep(1)

	assert.False(t, moved)
}

func TestNormalizePreviewCursorState_NegativeIndexWithItemsClampsToSectionFocus(t *testing.T) {
	m := newTestModelWithResults()
	m.addSelected("cat1")
	selected := m.getSelectedResults()
	m.previewCatID = "cat1"
	m.previewItemIndex = -9
	m.previewCollapsed = map[string]bool{"cat1": false}

	_, _, ok := m.normalizePreviewCursorState(selected)

	assert.True(t, ok)
	assert.Equal(t, -1, m.previewItemIndex)
}

func TestRenderSectionLine_ModerateBadge(t *testing.T) {
	m := newTestModel()
	m.width = 120
	m.previewCatID = "moderate"
	r := &types.ScanResult{
		Category: types.Category{
			ID:     "moderate",
			Name:   "Some Cache",
			Safety: types.SafetyLevelModerate,
		},
		Items:          []types.CleanableItem{{Path: "/tmp/some-cache", Size: 10}},
		TotalFileCount: 1,
	}

	line := m.renderSectionLine(r, false, false)

	assert.Contains(t, line, "[Moderate]")
}

func TestViewPreview_ClampsCurrentIndexWhenItemCountShrinks(t *testing.T) {
	m := newTestModelForPreview()
	m.previewItemIndex = 9
	m.resultMap["cat1"].Items = []types.CleanableItem{{Path: "/path/1", Size: 500}}

	_ = m.viewPreview()

	assert.Equal(t, 0, m.previewItemIndex)
}

func newTestBrowserDirs(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for name, size := range map[string]int{"aaa": 1, "zzz": 100} {
		require.NoError(t, os.Mkdir(filepath.Join(dir, name), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dir, name, "file"), make([]byte, size), 0o644))
	}
	return dir
}

func TestHandleDrillDownKey_EnterOpensHighlightedRow_WhenSortedByName(t *testing.T) {
	dir := newTestBrowserDirs(t)
	m := newTestModel()
	m.view = ViewPreview
	m.sortOrder = types.SortByName
	m.drillDownStack = []drillDownState{{path: dir, items: m.readDirectory(dir)}}

	m.handlePreviewKey(tea.KeyPressMsg{Code: tea.KeyEnter})

	require.Len(t, m.drillDownStack, 2)
	assert.Equal(t, filepath.Join(dir, "aaa"), m.drillDownStack[1].path)
}

func TestNewModel_UnreadableUserConfig_ShowsError(t *testing.T) {
	newTestBrokenUserConfig(t)

	m := NewModel(&types.Config{}, "test")

	require.Error(t, m.err)
	assert.Contains(t, m.View().Content, "loading user config")
}

func newTestBrokenUserConfig(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	path := filepath.Join(home, ".config", "mac-cleanup-go", "config.yaml")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte("excluded_paths: ["), 0o644))
	return path
}

func TestConfirmDialog_WarnsAboutPermanentDelete_WhileTargetIsStillScanning(t *testing.T) {
	m := newTestModel()
	m.width, m.height = 100, 40
	trash := types.NewScanResult(types.Category{ID: "trash", Name: "Trash", Method: types.MethodPermanent})
	m.scanning = true
	m.results = []*types.ScanResult{trash}
	m.resultMap = map[string]*types.ScanResult{"trash": trash}
	m.addSelected("trash")

	output := ansi.Strip(m.confirmDialog())

	assert.Contains(t, output, "Delete Permanently")
	assert.Contains(t, output, "can't be undone")
	assert.NotContains(t, output, "Move to Trash")
}
