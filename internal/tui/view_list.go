package tui

import (
	"fmt"
	"sort"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/2ykwang/mac-cleanup-go/internal/types"
	"github.com/2ykwang/mac-cleanup-go/internal/utils"
)

// GroupStat represents aggregated size statistics for a group
type GroupStat struct {
	Name string
	Size int64
}

// getGroupStats aggregates scan results by group, sorted by size descending
func (m *Model) getGroupStats() []GroupStat {
	if len(m.results) == 0 {
		return nil
	}

	// Build group ID -> name map
	groupNames := make(map[string]string)
	if m.config != nil {
		for _, g := range m.config.Groups {
			groupNames[g.ID] = g.Name
		}
	}

	// Aggregate sizes by group
	groupSizes := make(map[string]int64)
	for _, r := range m.results {
		groupSizes[r.Category.Group] += r.TotalSize
	}

	// Filter zero-byte groups and convert to slice
	var stats []GroupStat
	for groupID, size := range groupSizes {
		if size > 0 {
			name := groupNames[groupID]
			if name == "" {
				name = groupID // fallback to ID if name not found
			}
			stats = append(stats, GroupStat{Name: name, Size: size})
		}
	}

	// Sort by size descending
	sort.Slice(stats, func(i, j int) bool {
		return stats[i].Size > stats[j].Size
	})

	return stats
}

// formatGroupStats formats group statistics as a single line string
func (m *Model) formatGroupStats(stats []GroupStat) string {
	if len(stats) == 0 {
		return ""
	}

	var parts []string
	for _, s := range stats {
		parts = append(parts, fmt.Sprintf("%s: %s", s.Name, formatSize(s.Size)))
	}
	return m.styles.MutedStyle.Render(strings.Join(parts, "  "))
}

func (m *Model) pendingScanNames() string {
	const maxShow = 3
	var names []string
	remaining := 0
	for _, r := range m.results {
		if !m.scanDoneIDs[r.Category.ID] {
			if len(names) < maxShow {
				names = append(names, r.Category.Name)
			} else {
				remaining++
			}
		}
	}
	if len(names) == 0 && m.scanUnchecked > 0 {
		return fmt.Sprintf("waiting for %d more to respond", m.scanUnchecked)
	}
	result := strings.Join(names, ", ")
	if remaining > 0 {
		result += fmt.Sprintf(" +%d more", remaining)
	}
	return result
}

func (m *Model) listHeader(showSummary bool) string {
	var b strings.Builder

	b.WriteString(m.styles.HeaderStyle.Render("Mac Cleanup"))
	b.WriteString("\n")
	if m.scanning {
		fmt.Fprintf(&b, "%s Scanning...  %s\n",
			m.spinner.View(),
			m.styles.MutedStyle.Render(fmt.Sprintf("%d/%d", m.scanCompleted, m.scanTotal)))
		if pending := m.pendingScanNames(); pending != "" {
			b.WriteString(m.styles.MutedStyle.Render(fmt.Sprintf("  └ %s", pending)))
			b.WriteString("\n")
		}
	}

	// Update available notification
	if m.updateAvailable && m.latestVersion != "" {
		updateMsg := fmt.Sprintf("[↑] Update available: %s → %s (run: mac-cleanup update)",
			m.currentVersion, m.latestVersion)
		b.WriteString(m.styles.SuccessStyle.Render(updateMsg))
		b.WriteString("\n")
	}

	// Permission warning
	if !m.hasFullDiskAccess {
		b.WriteString(m.styles.WarningStyle.Render("[!] Limited access: Grant Full Disk Access in System Settings for complete scan"))
		b.WriteString("\n")
	}
	if m.dockerUnreachable {
		b.WriteString(m.styles.WarningStyle.Render("[!] Docker not responding: start Docker to include its cleanup"))
		b.WriteString("\n")
	}
	b.WriteString("\n")

	// Legend
	fmt.Fprintf(&b, "%s Safe      %s\n",
		m.styles.SuccessStyle.Render("●"), m.styles.MutedStyle.Render("Auto-regenerated caches"))
	fmt.Fprintf(&b, "%s Moderate  %s\n",
		m.styles.WarningStyle.Render("●"), m.styles.MutedStyle.Render("May need re-download or re-login"))
	fmt.Fprintf(&b, "%s Risky     %s\n",
		m.styles.DangerStyle.Render("●"), m.styles.MutedStyle.Render("May contain important data"))
	b.WriteString("\n")

	// Summary
	if showSummary {
		summary := fmt.Sprintf("Available: %s", m.styles.SizeStyle.Render(formatSize(m.getAvailableSize())))
		if m.hasSelection() {
			summary += fmt.Sprintf("  │  Selected: %s (%d)",
				m.styles.SizeStyle.Render(formatSize(m.getSelectedSize())), m.getSelectedCount())
		}
		b.WriteString(summary + "\n")
	}

	// Group statistics
	if stats := m.getGroupStats(); len(stats) > 0 {
		b.WriteString(m.formatGroupStats(stats) + "\n")
	}

	b.WriteString(m.styles.Divider(60) + "\n")

	return b.String()
}

func (m *Model) listFooter(includeHelp bool) string {
	var b strings.Builder

	// Show scan warnings after scan completes
	if !m.scanning && len(m.scanErrors) > 0 {
		b.WriteString(m.styles.WarningStyle.Render("[!] Scan warnings:"))
		b.WriteString("\n")
		for _, err := range m.scanErrors {
			errMsg := err.Error
			if len(errMsg) > 50 {
				errMsg = errMsg[:47] + "..."
			}
			b.WriteString(m.styles.MutedStyle.Render(fmt.Sprintf("    %s: %s", err.CategoryName, errMsg)))
			b.WriteString("\n")
		}
	}

	if includeHelp {
		b.WriteString("\n")
		b.WriteString(m.help.View(ListKeyMap))
	}

	return b.String()
}

func (m *Model) viewList() string {
	showSidePanel := false
	bodyWidth := m.width
	sideWidth := 0
	if m.width >= 100 {
		sideWidth = min(32, m.width/3)
		if m.width-sideWidth-2 >= 60 {
			bodyWidth = m.width - sideWidth - 2
			showSidePanel = true
		} else {
			sideWidth = 0
		}
	}

	header := m.listHeader(!showSidePanel)
	showHelpInFooter := !showSidePanel
	footer := m.listFooter(showHelpInFooter)
	helpContent := ""
	helpLines := 0
	if !showHelpInFooter {
		helpContent = m.help.View(ListKeyMap)
		if helpContent != "" {
			helpLines = countLines(helpContent) + 1
		}
	}
	visible := m.visibleLines(header, footer, helpLines)
	if visible < 16 {
		showSidePanel = false
		showHelpInFooter = true
		footer = m.listFooter(showHelpInFooter)
		helpContent = ""
		visible = m.visibleLines(header, footer, 0)
	}

	listContent := m.renderListBody(visible)
	if showSidePanel {
		if helpContent != "" {
			listContent = strings.TrimRight(listContent, "\n") + "\n\n" + helpContent
		}
		sideContent := m.renderListSidePanel(sideWidth)
		sideHeight := min(visible, lipgloss.Height(sideContent)+2)
		if sideHeight < 1 {
			sideHeight = 1
		}
		nameWidth, sizeWidth, countWidth := m.listColumnWidths()
		listContentWidth := listPrefixWidth + nameWidth + sizeWidth + countWidth + 2
		gapWidth := 8
		listWidth := listContentWidth
		if listWidth > bodyWidth {
			listWidth = bodyWidth
		}
		if listWidth < 1 {
			listWidth = 1
		}
		listStyle := lipgloss.NewStyle().Width(listWidth)
		sideStyle := lipgloss.NewStyle().
			Width(sideWidth).
			Height(sideHeight).
			Border(lipgloss.RoundedBorder()).
			BorderForeground(m.styles.Border).
			Padding(0, 1)
		spacer := strings.Repeat(" ", gapWidth)
		listContent = lipgloss.JoinHorizontal(lipgloss.Top, listStyle.Render(listContent), spacer, sideStyle.Render(sideContent))
	}

	var b strings.Builder
	b.WriteString(header)
	b.WriteString(listContent)
	if listContent != "" && footer != "" {
		b.WriteString("\n")
	}
	b.WriteString(footer)
	return b.String()
}

func (m *Model) renderListItem(idx int, r *types.ScanResult, nameWidth, sizeWidth, countWidth int) string {
	isCurrent := idx == m.cursor
	isManual := r.Category.Method == types.MethodManual

	cursor := "  "
	if isCurrent {
		cursor = m.styles.CursorStyle.Render("▸ ")
	}

	checkbox := "[ ]"
	if isManual {
		// Manual items cannot be selected - always show muted unchecked box
		checkbox = m.styles.MutedStyle.Render(" - ")
	} else if m.selected[r.Category.ID] {
		checkbox = m.styles.SuccessStyle.Render("[✓]")
	}

	dot := m.styles.SafetyDot(r.Category.Safety)

	name := r.Category.Name

	switch r.Category.Method {
	case types.MethodManual:
		name += " [Manual]"
	}
	// Truncate and pad using display width for consistent alignment
	name = padToWidth(truncateToWidth(name, nameWidth, false), nameWidth)
	if isManual {
		name = m.styles.MutedStyle.Render(name)
	}

	sizeText := utils.FormatSize(r.TotalSize)
	countText := fmt.Sprintf("%d", r.TotalFileCount)
	if m.scanning && r.TotalSize == 0 && r.TotalFileCount == 0 && len(r.Items) == 0 {
		sizeText = "-"
		countText = "-"
	}

	size := fmt.Sprintf("%*s", sizeWidth, sizeText)
	count := fmt.Sprintf("%*s", countWidth, countText)

	if isManual {
		size = m.styles.MutedStyle.Render(size)
		count = m.styles.MutedStyle.Render(count)
	} else {
		size = m.styles.SizeStyle.Render(size)
		count = m.styles.MutedStyle.Render(count)
	}

	return fmt.Sprintf("%s%s %s %s %s %s\n",
		cursor, checkbox, dot, name, size, count)
}

func (m *Model) renderListBody(visible int) string {
	var b strings.Builder

	if visible < 1 {
		return ""
	}

	if len(m.results) == 0 {
		if m.scanning {
			b.WriteString(m.styles.MutedStyle.Render("Scanning..."))
		} else {
			b.WriteString(m.styles.MutedStyle.Render("No items to clean."))
		}
		b.WriteString("\n")
		return b.String()
	}

	linesRemaining := visible
	nameWidth, sizeWidth, countWidth := m.listColumnWidths()
	if visible >= 2 {
		colHeader := fmt.Sprintf("%*s%-*s %*s %*s",
			listPrefixWidth, "",
			nameWidth, "Name", sizeWidth, "Size", countWidth, "Count")
		b.WriteString(m.styles.MutedStyle.Render(colHeader) + "\n")
		linesRemaining--
	}

	showPager := false
	itemsVisible := linesRemaining
	if len(m.results) > itemsVisible && itemsVisible > 0 {
		showPager = true
		itemsVisible--
	}

	if itemsVisible > 0 {
		// Adjust scroll
		m.scroll = adjustScrollFor(m.cursor, m.scroll, itemsVisible, len(m.results))

		for i, r := range m.results {
			if i < m.scroll || i >= m.scroll+itemsVisible {
				continue
			}
			b.WriteString(m.renderListItem(i, r, nameWidth, sizeWidth, countWidth))
		}
	}

	if showPager {
		b.WriteString(m.styles.MutedStyle.Render(fmt.Sprintf("\n  [%d/%d]", m.cursor+1, len(m.results))))
	}
	return b.String()
}

func (m *Model) renderListSidePanel(width int) string {
	var b strings.Builder

	b.WriteString(m.styles.HeaderStyle.Render("Summary"))
	b.WriteString("\n")
	fmt.Fprintf(&b, "%s %s", m.styles.MutedStyle.Render("Available:"), m.styles.SizeStyle.Render(formatSize(m.getAvailableSize())))
	b.WriteString("\n")
	fmt.Fprintf(&b, "%s %s (%s)",
		m.styles.MutedStyle.Render("Selected:"),
		m.styles.SizeStyle.Render(formatSize(m.getSelectedSize())),
		m.styles.TextStyle.Render(fmt.Sprintf("%d", m.getSelectedCount())))
	b.WriteString("\n")
	if m.hasSelection() {
		b.WriteString("\n")
		b.WriteString(m.styles.MutedStyle.Render("Selected Items"))
		b.WriteString("\n")
		b.WriteString(m.renderSelectedMiniList(width))
		b.WriteString("\n")
	}
	b.WriteString(m.styles.Divider(min(width-4, 30)))
	return b.String()
}

func (m *Model) renderSelectedMiniList(width int) string {
	selected := m.getSelectedResults()
	if len(selected) == 0 {
		return ""
	}

	contentWidth := width - 4
	if contentWidth < 10 {
		contentWidth = 10
	}

	var b strings.Builder
	limit := 6
	for i, r := range selected {
		if i >= limit {
			break
		}
		sizeStr := formatSize(r.TotalSize)
		nameWidth := contentWidth - lipgloss.Width(sizeStr) - 3
		if nameWidth < 8 {
			nameWidth = 8
		}
		name := truncateToWidth(r.Category.Name, nameWidth, false)
		name = padToWidth(name, nameWidth)
		dot := m.styles.SafetyDot(r.Category.Safety)
		fmt.Fprintf(&b, "%s %s %s\n", dot, name, m.styles.SizeStyle.Render(sizeStr))
	}

	if len(selected) > limit {
		b.WriteString(m.styles.MutedStyle.Render(fmt.Sprintf("+%d more", len(selected)-limit)))
	}

	return strings.TrimRight(b.String(), "\n")
}
