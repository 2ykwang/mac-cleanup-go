package tui

import (
	"cmp"
	"slices"
	"sort"
	"time"

	"charm.land/bubbles/v2/progress"
	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"

	"github.com/2ykwang/mac-cleanup-go/internal/logger"
	"github.com/2ykwang/mac-cleanup-go/internal/styles"
	"github.com/2ykwang/mac-cleanup-go/internal/types"
	"github.com/2ykwang/mac-cleanup-go/internal/utils"
)

// startScan checks every target in the background and scans each one as soon as
// it proves available, so one slow check can't hold up the screen or the rest.
func (m *Model) startScan() tea.Cmd {
	targets := m.registry.All()
	m.scanID++
	scanID := m.scanID
	m.scanUnchecked = len(targets)
	m.scanTotal = 0
	m.scanCompleted = 0
	m.dockerUnreachable = false
	clear(m.scanDoneIDs)
	m.results = m.results[:0]
	m.resultMap = make(map[string]*types.ScanResult)

	logger.Info("scan started", "registered", len(targets))

	if len(targets) == 0 {
		m.scanning = false
		logger.Info("scan skipped: no available scanners")
		return nil
	}

	cmds := make([]tea.Cmd, len(targets))
	for i, t := range targets {
		cmds[i] = func() tea.Msg {
			return targetCheckedMsg{scanID: scanID, target: t, available: t.IsAvailable()}
		}
	}
	return tea.Batch(cmds...)
}

func (m *Model) handleTargetChecked(msg targetCheckedMsg) tea.Cmd {
	m.scanUnchecked--
	cat := msg.target.Category()
	if !msg.available {
		if cat.ID == "docker" && utils.CommandExists("docker") {
			m.dockerUnreachable = true
		}
		m.finishScanIfDone()
		return nil
	}

	m.scanTotal++
	result := types.NewScanResult(cat)
	m.resultMap[cat.ID] = result
	m.keepCursorOnRow(func() {
		m.results = append(m.results, result)
		m.sortResults()
	})
	return func() tea.Msg {
		result, _ := msg.target.Scan()
		return scanResultMsg{scanID: msg.scanID, result: result}
	}
}

func (m *Model) sortResults() {
	order := make(map[string]int)
	if m.config != nil {
		for i, cat := range m.config.Categories {
			order[cat.ID] = i
		}
	}
	slices.SortStableFunc(m.results, func(a, b *types.ScanResult) int {
		return cmp.Or(
			cmp.Compare(b.TotalSize, a.TotalSize),
			cmp.Compare(order[a.Category.ID], order[b.Category.ID]),
		)
	})
}

// Update handles messages
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		return m.handleKey(msg)
	case tea.WindowSizeMsg:
		return m.handleWindowSize(msg)
	case spinner.TickMsg:
		return m.handleSpinnerTick(msg)
	case targetCheckedMsg:
		if msg.scanID == m.scanID {
			return m, m.handleTargetChecked(msg)
		}
	case scanResultMsg:
		if msg.scanID == m.scanID {
			m.handleScanResult(msg.result)
		}
	case directoryReadMsg:
		m.handleDirectoryRead(msg)
	case cleanProgressMsg:
		return m.handleCleanProgress(msg)
	case progress.FrameMsg:
		var cmd tea.Cmd
		m.cleaningProgress, cmd = m.cleaningProgress.Update(msg)
		return m, cmd
	case cleanItemDoneMsg:
		return m.handleCleanItemDone(msg)
	case cleanCategoryDoneMsg:
		return m.handleCleanCategoryDone(msg)
	case cleanDoneMsg:
		m.handleCleanDone(msg)
	case versionCheckMsg:
		m.latestVersion = msg.latestVersion
		m.updateAvailable = msg.updateAvailable
	case tea.BackgroundColorMsg:
		m.styles = styles.New(msg.IsDark())
		m.help.Styles = helpStyles(m.styles)
	}
	return m, nil
}

func (m *Model) handleWindowSize(msg tea.WindowSizeMsg) (tea.Model, tea.Cmd) {
	m.width, m.height = msg.Width, msg.Height
	m.help.SetWidth(msg.Width)
	return m, nil
}

func (m *Model) handleSpinnerTick(msg spinner.TickMsg) (tea.Model, tea.Cmd) {
	if m.scanning || m.view == ViewCleaning {
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd
	}
	return m, nil
}

func (m *Model) handleCleanProgress(msg cleanProgressMsg) (tea.Model, tea.Cmd) {
	m.cleaningCategory = msg.categoryName
	m.cleaningItem = msg.currentItem
	m.cleaningCurrent = msg.current
	m.cleaningTotal = msg.total

	// Update progress bar
	if m.cleaningTotal > 0 {
		percent := float64(m.cleaningCurrent) / float64(m.cleaningTotal)
		cmd := m.cleaningProgress.SetPercent(percent)
		return m, tea.Batch(cmd, m.waitForCleanProgress())
	}
	return m, m.waitForCleanProgress()
}

func (m *Model) handleCleanItemDone(msg cleanItemDoneMsg) (tea.Model, tea.Cmd) {
	// Add deleted item to recent deletions list
	m.recentDeleted.Push(DeletedItemEntry{
		Path:    msg.path,
		Name:    msg.name,
		Size:    msg.size,
		Success: msg.success,
		ErrMsg:  msg.errMsg,
	})
	return m, m.waitForCleanProgress()
}

func (m *Model) handleCleanCategoryDone(msg cleanCategoryDoneMsg) (tea.Model, tea.Cmd) {
	// Add completed category to list
	m.cleaningCompleted = append(m.cleaningCompleted, cleanedCategory{
		name:       msg.categoryName,
		freedSpace: msg.freedSpace,
		cleaned:    msg.cleanedItems,
		errors:     msg.errorCount,
	})
	m.cleaningCategory = ""
	m.cleaningItem = ""
	return m, m.waitForCleanProgress()
}

func (m *Model) handleCleanDone(msg cleanDoneMsg) {
	m.report = msg.report
	m.report.Duration = time.Since(m.startTime)
	m.recentDeleted.Clear()
	m.view = ViewReport

	logger.Info("cleaning completed",
		"freedSpace", m.report.FreedSpace,
		"cleanedItems", m.report.CleanedItems,
		"failedItems", m.report.FailedItems,
		"duration", m.report.Duration.String())
}

func (m *Model) handleScanResult(result *types.ScanResult) {
	if result != nil {
		m.scanDoneIDs[result.Category.ID] = true

		// Collect scan errors for display
		if result.Error != nil {
			m.scanErrors = append(m.scanErrors, scanErrorInfo{
				CategoryName: result.Category.Name,
				Error:        result.Error.Error(),
			})
		}

		if len(result.Items) > 0 {
			sort.Slice(result.Items, func(i, j int) bool {
				return result.Items[i].Size > result.Items[j].Size
			})
		}

		if existing, ok := m.resultMap[result.Category.ID]; ok {
			existing.Items = result.Items
			existing.TotalSize = result.TotalSize
			existing.TotalFileCount = result.TotalFileCount
			existing.Error = result.Error
		} else {
			m.results = append(m.results, result)
			m.resultMap[result.Category.ID] = result
		}

		m.keepCursorOnRow(m.sortResults)
	}
	m.scanCompleted++
	m.finishScanIfDone()
}

func (m *Model) finishScanIfDone() {
	if m.scanUnchecked > 0 || m.scanCompleted < m.scanTotal {
		return
	}
	m.scanning = false
	m.finalizeScanResults()
}

// keepCursorOnRow runs reorder and moves the cursor to wherever its row went,
// so a key press during a scan acts on the row the user was looking at. Until
// the user touches the list, the cursor stays put to keep the top rows in view.
func (m *Model) keepCursorOnRow(reorder func()) {
	var current *types.ScanResult
	if m.cursorTouched && m.cursor < len(m.results) {
		current = m.results[m.cursor]
	}
	reorder()
	if i := slices.Index(m.results, current); i >= 0 {
		m.cursor = i
	}
	m.cursor = clamp(m.cursor, max(len(m.results)-1, 0))
}

func (m *Model) finalizeScanResults() {
	filtered := make([]*types.ScanResult, 0, len(m.results))
	m.resultMap = make(map[string]*types.ScanResult)
	var totalSize int64
	for _, result := range m.results {
		if result.TotalSize <= 0 {
			// The row disappears, so its selection must not linger in the count.
			m.removeSelected(result.Category.ID)
			continue
		}
		filtered = append(filtered, result)
		m.resultMap[result.Category.ID] = result
		totalSize += result.TotalSize
	}
	m.keepCursorOnRow(func() { m.results = filtered })

	logger.Info("scan completed",
		"categories", len(filtered),
		"totalSize", totalSize,
		"errors", len(m.scanErrors))
}
