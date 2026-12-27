package tui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/2ykwang/mac-cleanup-go/internal/target"
	"github.com/2ykwang/mac-cleanup-go/internal/utils"
)

// Hint dialog (shown when user presses enter without any selection)

func (m *Model) hintDialog() string {
	boxWidth := min(56, m.width-4)
	if boxWidth < 24 {
		boxWidth = m.width
	}

	var b strings.Builder
	b.WriteString(m.styles.HeaderStyle.Render("Nothing selected yet"))
	b.WriteString("\n\n")
	b.WriteString(m.styles.TextStyle.Render("Use [space] or [a] to choose what to clean."))
	b.WriteString("\n\n")
	b.WriteString(m.styles.HelpStyle.Render("Press esc to dismiss"))

	boxStyle := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(m.styles.Border).
		Padding(1, 2).
		Width(boxWidth)

	return boxStyle.Render(b.String())
}

// Confirm dialog view

func (m *Model) viewConfirm() string {
	base := lipgloss.NewStyle().Faint(true).Render(m.viewPreview())
	return overlayCentered(base, m.confirmDialog(), m.width, m.height)
}

// Guide dialog view

func (m *Model) viewGuide() string {
	if m.guideCategory == nil {
		return m.viewList()
	}

	cat := m.guideCategory

	// Calculate box width: 80% of terminal width
	boxWidth := m.width * 8 / 10
	if boxWidth < 50 {
		boxWidth = 50
	}
	// Content width = box width - borders(2) - padding(4)
	contentWidth := boxWidth - 6

	var b strings.Builder

	// Title
	b.WriteString(m.styles.HeaderStyle.Render(cat.Name))
	b.WriteString("\n\n")

	// Note (warning) - truncate if too long
	if cat.Note != "" {
		note := cat.Note
		if len(note) > contentWidth-4 {
			note = note[:contentWidth-7] + "..."
		}
		b.WriteString(m.styles.DangerStyle.Render("⚠ " + note))
		b.WriteString("\n\n")
	}

	b.WriteString(m.styles.Divider(contentWidth) + "\n\n")

	// Guide (deletion method)
	b.WriteString(m.styles.TextStyle.Render("How to delete:"))
	b.WriteString("\n")
	guideText := cat.Guide
	if guideText == "" {
		guideText = "This item must be deleted manually within the app."
	}
	// Render each line of guide text
	for _, line := range strings.Split(strings.TrimSpace(guideText), "\n") {
		b.WriteString(m.styles.MutedStyle.Render(line))
		b.WriteString("\n")
	}
	b.WriteString("\n")

	// Paths with cursor
	if len(cat.Paths) > 0 {
		b.WriteString(m.styles.TextStyle.Render("Paths:"))
		b.WriteString("\n")
		for i, path := range cat.Paths {
			// Truncate long paths from the beginning
			displayPath := path
			if len(displayPath) > contentWidth-4 {
				displayPath = "..." + displayPath[len(displayPath)-(contentWidth-7):]
			}

			if i == m.guidePathIndex {
				b.WriteString(m.styles.CursorStyle.Render("▸ ") + m.styles.MutedStyle.Render(displayPath))
			} else {
				b.WriteString("  " + m.styles.MutedStyle.Render(displayPath))
			}
			b.WriteString("\n")
		}
		b.WriteString("\n")
	}

	b.WriteString(m.styles.Divider(contentWidth) + "\n\n")

	// Key hints
	b.WriteString(m.styles.HelpStyle.Render("↑↓ Select • o Open • Esc Close"))

	// Create a fixed-width box
	boxStyle := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(m.styles.Border).
		Padding(1, 2).
		Width(boxWidth)

	content := boxStyle.Render(b.String())
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, content)
}

const permanentMark = " (permanent)"

func (m *Model) confirmDialog() string {
	boxWidth := min(72, m.width-4)
	if boxWidth < 40 {
		boxWidth = min(m.width-2, 40)
	}
	if boxWidth < 24 {
		boxWidth = m.width
	}
	if boxWidth < 0 {
		boxWidth = m.width
	}
	if boxWidth > m.width {
		boxWidth = m.width
	}
	contentWidth := boxWidth - 6
	if contentWidth < 0 {
		contentWidth = 0
	}

	maxBoxHeight := m.height - 2
	if maxBoxHeight < 0 {
		maxBoxHeight = 0
	}
	contentHeight := maxBoxHeight - 4
	if contentHeight < 0 {
		contentHeight = 0
	}

	buttons := m.confirmButtons()
	if contentWidth > 0 {
		buttons = lipgloss.PlaceHorizontal(contentWidth, lipgloss.Center, buttons)
	}
	help := m.help
	if contentWidth > 0 {
		help.SetWidth(contentWidth)
	}
	helpView := help.View(ConfirmKeyMap)

	trashed, permanent := m.selectedDisposal()
	nameWidth, sizeWidth := confirmItemColumns(contentWidth)

	buildSections := func(compact bool) ([]string, []string) {
		var head []string
		var tail []string

		head = append(head, m.styles.HeaderStyle.Render("Confirm Cleanup"))
		if !compact {
			head = append(head, "")
		}
		if contentWidth > 0 && !compact {
			head = append(head, m.styles.Divider(contentWidth))
			tail = append(tail, m.styles.Divider(contentWidth))
		}

		total := func(label string, size int64) string {
			return fmt.Sprintf("  %s %*s", padToWidth(truncateToWidth(label, nameWidth+2, false), nameWidth+2), sizeWidth, formatSize(size))
		}
		if trashed.any {
			tail = append(tail, m.styles.SelectedStyle.Render(total("Move to Trash", trashed.size)))
		}
		if permanent.any {
			tail = append(tail, m.styles.DangerStyle.Bold(true).Render(total("Delete permanently", permanent.size)))
		}
		if !compact {
			tail = append(tail, "")
			if trashed.any {
				tail = append(tail, m.styles.MutedStyle.Render("  Restore from Trash if needed. Empty it to free the space."))
			}
			if permanent.any {
				tail = append(tail, m.styles.MutedStyle.Render("  Permanent deletes can't be undone."))
			}
			tail = append(tail, "")
		}
		tail = append(tail, buttons)
		tail = append(tail, splitLines(helpView)...)

		return head, tail
	}

	head, tail := buildSections(false)
	availableForItems := contentHeight - len(head) - len(tail)
	if availableForItems < 0 && contentHeight > 0 {
		head, tail = buildSections(true)
		availableForItems = contentHeight - len(head) - len(tail)
	}
	if availableForItems < 0 {
		availableForItems = 0
	}

	var itemLines []string
	selected := m.getSelectedResults()
	totalSelected := len(selected)
	showScrollInfo := false
	visibleItems := availableForItems
	if totalSelected > availableForItems && availableForItems >= 2 {
		showScrollInfo = true
		visibleItems = availableForItems - 1
	}
	if visibleItems < 0 {
		visibleItems = 0
	}

	if nameWidth > 0 && sizeWidth > 0 && visibleItems > 0 {
		maxScroll := totalSelected - visibleItems
		if maxScroll < 0 {
			maxScroll = 0
		}
		if m.confirmScroll > maxScroll {
			m.confirmScroll = maxScroll
		}
		if m.confirmScroll < 0 {
			m.confirmScroll = 0
		}

		start := m.confirmScroll
		end := start + visibleItems
		if end > totalSelected {
			end = totalSelected
		}

		for i := start; i < end; i++ {
			r := selected[i]
			dot := m.styles.SafetyDot(r.Category.Safety)
			effectiveSize := m.getEffectiveSize(r)
			size := fmt.Sprintf("%*s", sizeWidth, utils.FormatSize(effectiveSize))
			mark := ""
			if trashed.any && target.DeletesPermanently(r.Category) && nameWidth > len(permanentMark)+4 {
				mark = permanentMark
			}
			name := truncateToWidth(r.Category.Name, nameWidth-len(mark), false) + m.styles.MutedStyle.Render(mark)
			name = padToWidth(name, nameWidth)
			itemLines = append(itemLines, fmt.Sprintf("  %s %s %s", dot, name, size))
		}
	}

	lines := append([]string{}, head...)
	lines = append(lines, itemLines...)
	if showScrollInfo && totalSelected > 0 && visibleItems > 0 && len(itemLines) > 0 {
		start := m.confirmScroll + 1
		end := m.confirmScroll + len(itemLines)
		if end > totalSelected {
			end = totalSelected
		}
		info := fmt.Sprintf("Showing %d-%d of %d", start, end, totalSelected)
		if contentWidth > 0 {
			info = truncateToWidth(info, contentWidth, false)
		}
		lines = append(lines, m.styles.MutedStyle.Render(info))
	}
	lines = append(lines, tail...)
	content := strings.Join(lines, "\n")

	boxStyle := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(m.styles.Border).
		Padding(1, 2).
		Width(boxWidth)

	return boxStyle.Render(content)
}

type disposal struct {
	any  bool
	size int64
}

// selectedDisposal splits the selection by where the items will go. A target
// still being scanned counts, because its items join the cleanup on arrival.
func (m *Model) selectedDisposal() (trashed, permanent disposal) {
	for _, r := range m.getSelectedResults() {
		if !m.hasCleanableItem(r) && (!m.scanning || m.scanDoneIDs[r.Category.ID]) {
			continue
		}
		d := &trashed
		if target.DeletesPermanently(r.Category) {
			d = &permanent
		}
		d.any = true
		d.size += m.getEffectiveSize(r)
	}
	return trashed, permanent
}

func (m *Model) confirmButtons() string {
	cancelStyle := m.styles.ButtonStyle
	if m.confirmChoice == confirmCancel {
		cancelStyle = m.styles.ButtonActiveStyle
	}
	deleteStyle := m.styles.ButtonDangerStyle
	if m.confirmChoice == confirmDelete {
		deleteStyle = m.styles.ButtonDangerActiveStyle
	}

	label := "Move to Trash"
	if trashed, permanent := m.selectedDisposal(); permanent.any {
		label = "Delete Permanently"
		if trashed.any {
			label = "Clean Up"
		}
	}

	cancel := cancelStyle.Render("Cancel")
	del := deleteStyle.Render(label)
	return lipgloss.JoinHorizontal(lipgloss.Top, cancel, "  ", del)
}

func confirmItemColumns(contentWidth int) (int, int) {
	if contentWidth <= 0 {
		return 0, 0
	}

	indentWidth := 2
	sizeWidth := colSize
	nameWidth := contentWidth - indentWidth - 3 - sizeWidth
	if nameWidth < 8 {
		nameWidth = 8
		sizeWidth = contentWidth - indentWidth - 3 - nameWidth
	}
	if sizeWidth < 6 {
		sizeWidth = 6
		nameWidth = contentWidth - indentWidth - 3 - sizeWidth
	}
	if nameWidth < 1 {
		nameWidth = 1
	}
	if sizeWidth < 1 {
		sizeWidth = 1
	}

	return nameWidth, sizeWidth
}
