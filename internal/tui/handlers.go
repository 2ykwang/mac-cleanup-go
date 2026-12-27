package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/2ykwang/mac-cleanup-go/internal/types"
	"github.com/2ykwang/mac-cleanup-go/internal/utils"
)

const lockedItemStatusMessage = "In use by another process. Can't select."

func (m *Model) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.err != nil {
		// The error replaces every view, so no other key may change hidden state.
		switch msg.String() {
		case "ctrl+c", "q":
			return m, tea.Quit
		}
		return m, nil
	}

	if m.showHelp {
		return m.handleHelpKey(msg)
	}

	switch m.view {
	case ViewList:
		return m.handleListKey(msg)
	case ViewPreview:
		return m.handlePreviewKey(msg)
	case ViewConfirm:
		return m.handleConfirmKey(msg)
	case ViewGuide:
		return m.handleGuideKey(msg)
	case ViewCleaning:
		if msg.String() == "ctrl+c" {
			return m, tea.Quit
		}
	case ViewReport:
		return m.handleReportKey(msg)
	}
	return m, nil
}

func (m *Model) handleReportKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "?":
		return m.toggleHelp()
	case "ctrl+c", "q":
		return m, tea.Quit
	case "up", "k":
		m.reportScroll = clamp(m.reportScroll-1, m.maxReportScroll())
	case "down", "j":
		m.reportScroll = clamp(m.reportScroll+1, m.maxReportScroll())
	case "enter", "space":
		// Return to main screen and rescan
		return m, m.startRescanCmd()
	}
	return m, nil
}

func (m *Model) handleListKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.showHint {
		if msg.String() == "esc" {
			m.showHint = false
		}
		return m, nil
	}
	switch msg.String() {
	case "?":
		return m.toggleHelp()
	case "ctrl+c", "q":
		return m, tea.Quit
	case "up", "k":
		m.cursorTouched = true
		if m.cursor > 0 {
			m.cursor--
		}
	case "down", "j":
		m.cursorTouched = true
		if m.cursor < len(m.results)-1 {
			m.cursor++
		}
	case "space":
		m.cursorTouched = true
		if len(m.results) > 0 && m.cursor < len(m.results) {
			r := m.results[m.cursor]
			// Open guide popup for manual categories
			if r.Category.Method == types.MethodManual {
				m.guideCategory = &r.Category
				m.guidePathIndex = 0
				m.view = ViewGuide
				break
			}
			id := r.Category.ID
			wasSelected := m.selected[id]
			if wasSelected {
				m.removeSelected(id)
			} else {
				m.addSelected(id)
			}

			// Auto-exclude all items for risky categories when newly selected
			if m.selected[id] && !wasSelected && r.Category.Safety == types.SafetyLevelRisky {
				m.autoExcludeCategory(id, r)
			}
		}
	case "a", "A":
		// Select all (excluding manual categories)
		for _, r := range m.results {
			// Skip manual categories - they cannot be selected
			if r.Category.Method == types.MethodManual {
				continue
			}
			wasSelected := m.selected[r.Category.ID]
			m.addSelected(r.Category.ID)

			// Auto-exclude all items for risky categories when newly selected
			if m.selected[r.Category.ID] && !wasSelected && r.Category.Safety == types.SafetyLevelRisky {
				m.autoExcludeCategory(r.Category.ID, r)
			}
		}
	case "d", "D":
		// Deselect all
		m.clearSelections()
	case "enter", "p":
		if m.hasSelection() {
			m.drillDownStack = m.drillDownStack[:0]
			m.previewCatID = ""
			m.resetPreviewSelection()
			m.clearFilter()
			// Find first selected category
			for _, r := range m.results {
				if m.selected[r.Category.ID] {
					m.previewCatID = r.Category.ID
					break
				}
			}
			m.initializePreviewSections()
			m.view = ViewPreview
		} else {
			m.showHint = true
		}
	}
	return m, nil
}

func (m *Model) handlePreviewKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	// Handle filter typing mode first
	if m.filterState == FilterTyping {
		return m.handleFilterTypingKey(msg)
	}

	if len(m.drillDownStack) > 0 {
		return m.handleDrillDownKey(msg)
	}

	switch msg.String() {
	case "?":
		return m.toggleHelp()
	case "ctrl+c", "q":
		return m, tea.Quit
	case "esc", "n":
		// Clear filter if applied, otherwise go back
		if m.filterState == FilterApplied {
			m.clearFilter()
			m.resetPreviewSelection()
			return m, nil
		}
		m.view = ViewList
	case "up", "k":
		m.movePreviewCursor(-1)
	case "down", "j":
		m.movePreviewCursor(1)
	case "left", "h":
		m.collapseCurrentSection()
	case "right", "l":
		m.expandCurrentSection()
	case "tab", "]":
		if m.filterState != FilterNone {
			m.clearFilter()
		}
		if m.movePreviewSection(1) {
			m.previewScroll = 0
		}
	case "shift+tab", "[":
		if m.filterState != FilterNone {
			m.clearFilter()
		}
		if m.movePreviewSection(-1) {
			m.previewScroll = 0
		}
	case "space":
		if m.previewItemIndex < 0 {
			m.toggleCurrentSection()
			return m, nil
		}
		// Toggle exclusion for current item (use visible items after filter/sort)
		r := m.getPreviewCatResult()
		item := m.getCurrentPreviewItem()
		if r != nil && item != nil {
			if item.Status == types.ItemStatusProcessLocked {
				m.statusMessage = lockedItemStatusMessage
				return m, nil
			}
			m.toggleExclude(r.Category.ID, item.Path)
			if m.statusMessage == lockedItemStatusMessage {
				m.statusMessage = ""
			}
		}
	case "enter":
		if m.previewItemIndex < 0 {
			m.toggleCurrentSection()
			return m, nil
		}
		// Drill down into directory (use visible items after filter/sort)
		item := m.getCurrentPreviewItem()
		if item != nil && item.IsDirectory {
			items := m.readDirectory(item.Path)
			if len(items) > 0 {
				m.drillDownStack = append(m.drillDownStack, drillDownState{
					path:   item.Path,
					items:  items,
					cursor: 0,
					scroll: 0,
				})
			}
		}
	case "y":
		m.enterConfirm()
	case "a", "A":
		// Include all items in current category (clear exclusions)
		if r := m.getPreviewCatResult(); r != nil {
			m.clearExcludeCategory(r.Category.ID)
		}
	case "d", "D":
		// Exclude all items in current category
		if r := m.getPreviewCatResult(); r != nil {
			m.autoExcludeCategory(r.Category.ID, r)
		}
	case "o":
		// Open in Finder (use visible items after filter/sort)
		item := m.getCurrentPreviewItem()
		if item != nil {
			if err := utils.OpenInFinder(item.Path); err != nil {
				m.statusMessage = "Path not found"
			} else {
				m.statusMessage = ""
			}
		}
	case "s":
		// Toggle sort order
		m.sortOrder = m.sortOrder.Next()
		m.resetPreviewSelection()
	case "pgdown":
		// Page down
		m.movePreviewCursor(m.pageSize())
	case "pgup":
		// Page up
		m.movePreviewCursor(-m.pageSize())
	case "shift+down", "J":
		// Page down via Shift modifier
		m.movePreviewCursor(m.pageSize())
	case "shift+up", "K":
		// Page up via Shift modifier
		m.movePreviewCursor(-m.pageSize())
	case "home":
		// Go to first item
		if m.isSectionCollapsed(m.previewCatID) {
			m.previewItemIndex = -1
			m.previewScroll = 0
			m.updatePreviewStatusMessage()
		} else {
			m.setPreviewCursor(0, 0)
		}
	case "end":
		// Go to last item
		total := m.previewItemsCount()
		if m.isSectionCollapsed(m.previewCatID) || total == 0 {
			m.previewItemIndex = -1
			m.previewScroll = 0
			m.updatePreviewStatusMessage()
		} else {
			m.setPreviewCursor(total-1, total-1)
		}
	case "/":
		// Enter search mode
		return m, m.startFilterTyping()
	}
	return m, nil
}

func (m *Model) handleFilterTypingKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "enter":
		// Apply the filter
		m.applyFilter()
		return m, nil
	case "esc":
		// Cancel search
		m.clearFilter()
		return m, nil
	case "ctrl+c":
		return m, tea.Quit
	}

	// Pass other keys to textinput and reset cursor for real-time filtering
	var cmd tea.Cmd
	m.filterInput, cmd = m.filterInput.Update(msg)
	// Reset cursor position when filter changes
	m.resetPreviewSelection()
	return m, cmd
}

func (m *Model) handleConfirmKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "?":
		return m.toggleHelp()
	case "ctrl+c", "q":
		return m, tea.Quit
	case "up", "k":
		m.moveConfirmScroll(-1)
	case "down", "j":
		m.moveConfirmScroll(1)
	case "pgup":
		m.moveConfirmScroll(-m.pageSize())
	case "pgdown":
		m.moveConfirmScroll(m.pageSize())
	case "home":
		m.setConfirmScroll(0)
	case "end":
		m.setConfirmScroll(len(m.getSelectedResults()))
	case "left", "h":
		m.confirmChoice = confirmCancel
	case "right", "l":
		m.confirmChoice = confirmDelete
	case "tab", "shift+tab":
		m.toggleConfirmChoice()
	case "enter":
		if m.confirmChoice == confirmDelete {
			m.view = ViewCleaning
			m.startTime = time.Now()
			return m, tea.Batch(m.spinner.Tick, m.doClean())
		}
		m.view = ViewPreview
	case "esc":
		m.view = ViewPreview
	}
	return m, nil
}

func (m *Model) enterConfirm() {
	m.view = ViewConfirm
	m.confirmChoice = confirmCancel
	m.confirmScroll = 0
}

func (m *Model) toggleConfirmChoice() {
	if m.confirmChoice == confirmDelete {
		m.confirmChoice = confirmCancel
		return
	}
	m.confirmChoice = confirmDelete
}

func (m *Model) moveConfirmScroll(delta int) {
	m.setConfirmScroll(m.confirmScroll + delta)
}

func (m *Model) setConfirmScroll(index int) {
	max := len(m.getSelectedResults()) - 1
	if max < 0 {
		max = 0
	}
	if index < 0 {
		index = 0
	}
	if index > max {
		index = max
	}
	m.confirmScroll = index
}

func (m *Model) handleDrillDownKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	state := &m.drillDownStack[len(m.drillDownStack)-1]

	switch msg.String() {
	case "?":
		return m.toggleHelp()
	case "ctrl+c", "q":
		return m, tea.Quit
	case "esc", "backspace", "n":
		m.drillDownStack = m.drillDownStack[:len(m.drillDownStack)-1]
	case "up", "k":
		m.moveDrillCursor(state, -1)
	case "down", "j":
		m.setDrillCursor(state, state.cursor+1, len(state.items)-1)
	case "enter":
		if state.cursor < len(state.items) {
			item := state.items[state.cursor]
			if item.IsDirectory {
				items := m.readDirectory(item.Path)
				if len(items) > 0 {
					m.drillDownStack = append(m.drillDownStack, drillDownState{
						path:   item.Path,
						items:  items,
						cursor: 0,
						scroll: 0,
					})
				}
			}
		}
	case "o":
		// Open in Finder
		if state.cursor < len(state.items) {
			path := state.items[state.cursor].Path
			if err := utils.OpenInFinder(path); err != nil {
				m.statusMessage = "Path not found"
			} else {
				m.statusMessage = ""
			}
		}
	case "s":
		// Toggle sort order
		m.sortOrder = m.sortOrder.Next()
		state.cursor = 0
		state.scroll = 0
	case "pgdown":
		// Page down
		m.setDrillCursor(state, state.cursor+m.pageSize(), len(state.items)-1)
	case "pgup":
		// Page up
		m.moveDrillCursor(state, -m.pageSize())
	case "home":
		// Go to first item
		m.setDrillCursor(state, 0, 0)
	case "end":
		// Go to last item
		if len(state.items) > 0 {
			m.setDrillCursor(state, len(state.items)-1, len(state.items)-1)
		}
	}
	return m, nil
}

// handleGuideKey handles key events in the guide popup view
func (m *Model) handleGuideKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c", "q":
		return m, tea.Quit
	case "esc", "enter", "space":
		m.guideCategory = nil
		m.guidePathIndex = 0
		m.view = ViewList
	case "up", "k":
		if m.guidePathIndex > 0 {
			m.guidePathIndex--
		}
	case "down", "j":
		if m.guideCategory != nil && m.guidePathIndex < len(m.guideCategory.Paths)-1 {
			m.guidePathIndex++
		}
	case "o":
		// Open selected path in Finder
		if m.guideCategory != nil && len(m.guideCategory.Paths) > 0 {
			path := m.guideCategory.Paths[m.guidePathIndex]
			// Strip glob patterns to find openable parent directory
			path = utils.StripGlobPattern(path)
			if err := utils.OpenInFinder(path); err != nil {
				m.statusMessage = "Path not found"
			} else {
				m.statusMessage = ""
			}
		}
	}
	return m, nil
}

func (m *Model) startRescanCmd() tea.Cmd {
	m.resetForRescan()
	return tea.Batch(m.spinner.Tick, m.startScan())
}

func (m *Model) resetForRescan() {
	m.view = ViewList
	m.clearSelections()
	m.excluded = m.userConfig.ExcludedPathsMap()
	m.scanErrors = nil
	m.results = make([]*types.ScanResult, 0)
	m.resultMap = make(map[string]*types.ScanResult)
	m.cursor = 0
	m.cursorTouched = false
	m.scroll = 0
	m.previewCatID = ""
	m.previewCollapsed = make(map[string]bool)
	m.reportScroll = 0
	m.reportLines = nil
	m.scanning = true
}

func (m *Model) resetPreviewSelection() {
	m.previewItemIndex = 0
	m.previewScroll = 0
	m.updatePreviewStatusMessage()
}

func (m *Model) clearFilter() {
	m.filterState = FilterNone
	m.filterText = ""
	m.filterInput.Blur()
}

func (m *Model) applyFilter() {
	m.filterText = m.filterInput.Value()
	m.filterState = FilterApplied
	m.filterInput.Blur()
	m.resetPreviewSelection()
}

func (m *Model) startFilterTyping() tea.Cmd {
	m.filterState = FilterTyping
	m.filterInput.SetValue("")
	m.filterInput.Focus()
	return m.filterInput.Focus()
}

func (m *Model) maxReportScroll() int {
	visible := m.availableLines(m.reportHeader(), m.reportFooter())
	maxScroll := len(m.reportLines) - visible
	if maxScroll < 0 {
		return 0
	}
	return maxScroll
}

func clamp(value, max int) int {
	if value < 0 {
		return 0
	}
	if value > max {
		return max
	}
	return value
}

func (m *Model) toggleHelp() (tea.Model, tea.Cmd) {
	m.showHelp = !m.showHelp
	m.helpScroll = 0
	return m, nil
}

func setCursor(index int, max int, cursor *int, scroll *int) {
	if max < 0 {
		return
	}
	if index < 0 {
		index = 0
	}
	if index > max {
		index = max
	}
	*cursor = index
	*scroll = 0
}

func moveCursor(delta int, max int, cursor *int, scroll *int) {
	setCursor(*cursor+delta, max, cursor, scroll)
}

func (m *Model) movePreviewCursor(delta int) {
	if delta == 0 {
		return
	}

	step := 1
	if delta < 0 {
		step = -1
		delta = -delta
	}
	for i := 0; i < delta; i++ {
		if !m.movePreviewCursorStep(step) {
			break
		}
	}
	m.updatePreviewStatusMessage()
}

func (m *Model) movePreviewCursorStep(step int) bool {
	selected := m.getSelectedResults()
	currentSection, itemCount, ok := m.normalizePreviewCursorState(selected)
	if !ok {
		return false
	}
	if step > 0 {
		return m.movePreviewForward(selected, currentSection, itemCount)
	}
	return m.movePreviewBackward(selected, currentSection)
}

func (m *Model) normalizePreviewCursorState(selected []*types.ScanResult) (int, int, bool) {
	if len(selected) == 0 {
		return 0, 0, false
	}

	m.ensurePreviewCategory(selected)
	currentSection := 0
	for i, r := range selected {
		if r.Category.ID == m.previewCatID {
			currentSection = i
			break
		}
	}

	itemCount := m.previewItemsCount()
	switch {
	case m.isSectionCollapsed(m.previewCatID), itemCount == 0:
		m.previewItemIndex = -1
	case m.previewItemIndex >= itemCount:
		m.previewItemIndex = itemCount - 1
	case m.previewItemIndex < -1:
		m.previewItemIndex = -1
	}

	return currentSection, itemCount, true
}

func (m *Model) movePreviewForward(selected []*types.ScanResult, currentSection, itemCount int) bool {
	if m.previewItemIndex < 0 {
		if !m.isSectionCollapsed(m.previewCatID) && itemCount > 0 {
			m.previewItemIndex = 0
			return true
		}
		if currentSection >= len(selected)-1 {
			return false
		}
		m.jumpToPreviewSection(selected, currentSection+1)
		return true
	}

	if m.previewItemIndex < itemCount-1 {
		m.previewItemIndex++
		return true
	}
	if currentSection >= len(selected)-1 {
		return false
	}
	m.jumpToPreviewSection(selected, currentSection+1)
	return true
}

func (m *Model) movePreviewBackward(selected []*types.ScanResult, currentSection int) bool {
	if m.previewItemIndex > 0 {
		m.previewItemIndex--
		return true
	}
	if m.previewItemIndex == 0 {
		m.previewItemIndex = -1
		return true
	}

	// Section-level focus: jump to previous section.
	if currentSection > 0 {
		m.jumpToPreviewSection(selected, currentSection-1)
		prevCount := m.previewItemsCount()
		if !m.isSectionCollapsed(m.previewCatID) && prevCount > 0 {
			m.previewItemIndex = prevCount - 1
		}
		return true
	}

	m.previewItemIndex = -1
	return false
}

func (m *Model) jumpToPreviewSection(selected []*types.ScanResult, sectionIndex int) {
	if sectionIndex < 0 || sectionIndex >= len(selected) {
		return
	}
	m.previewCatID = selected[sectionIndex].Category.ID
	m.previewItemIndex = -1
}

func (m *Model) setPreviewCursor(index int, max int) {
	setCursor(index, max, &m.previewItemIndex, &m.previewScroll)
	m.updatePreviewStatusMessage()
}

func (m *Model) updatePreviewStatusMessage() {
	if m.isSectionCollapsed(m.previewCatID) {
		if m.statusMessage == lockedItemStatusMessage {
			m.statusMessage = ""
		}
		return
	}
	item := m.getCurrentPreviewItem()
	if item != nil && item.Status == types.ItemStatusProcessLocked {
		m.statusMessage = lockedItemStatusMessage
		return
	}
	if m.statusMessage == lockedItemStatusMessage {
		m.statusMessage = ""
	}
}

func (m *Model) moveDrillCursor(state *drillDownState, delta int) {
	if state == nil || len(state.items) == 0 {
		return
	}
	moveCursor(delta, len(state.items)-1, &state.cursor, &state.scroll)
}

func (m *Model) setDrillCursor(state *drillDownState, index int, max int) {
	setCursor(index, max, &state.cursor, &state.scroll)
}
