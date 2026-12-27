package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/2ykwang/mac-cleanup-go/internal/target"
	"github.com/2ykwang/mac-cleanup-go/internal/utils"
)

func (m *Model) reportHeader() string {
	var b strings.Builder

	b.WriteString(m.styles.HeaderStyle.Render("Cleanup Complete"))
	b.WriteString("\n\n")

	// Summary
	trashed, permanent, deleted := target.DisposedSizes(m.report)
	if trashed > 0 || !deleted {
		fmt.Fprintf(&b, "To Trash:  %s\n", m.styles.SizeStyle.Render(formatSize(trashed)))
	}
	if deleted {
		fmt.Fprintf(&b, "Deleted:   %s\n", m.styles.SizeStyle.Render(formatSize(permanent)))
	}
	fmt.Fprintf(&b, "Succeeded: %s\n", m.styles.SuccessStyle.Render(fmt.Sprintf("%d", m.report.CleanedItems)))
	if m.report.FailedItems > 0 {
		fmt.Fprintf(&b, "Failed:    %s\n", m.styles.DangerStyle.Render(fmt.Sprintf("%d", m.report.FailedItems)))
	}
	fmt.Fprintf(&b, "Time:      %s\n\n", m.report.Duration.Round(time.Millisecond))

	b.WriteString(m.styles.Divider(m.reportDividerWidth()) + "\n")

	return b.String()
}

func (m *Model) reportFooter() string {
	return "\n" + m.help.View(ReportKeyMap)
}

func (m *Model) viewReport() string {
	// Build report lines if not already built
	if m.reportLines == nil {
		m.reportLines = m.buildReportLines()
	}

	header := m.reportHeader()
	footer := m.reportFooter()
	visible := m.availableLines(header, footer)

	var b strings.Builder
	b.WriteString(header)

	// Adjust scroll
	totalLines := len(m.reportLines)
	m.reportScroll = adjustScrollFor(m.reportScroll, m.reportScroll, visible, totalLines)

	start := m.reportScroll
	end := start + visible
	if end > totalLines {
		end = totalLines
	}

	// Show scroll indicator at top if scrolled
	if m.reportScroll > 0 {
		b.WriteString(m.styles.MutedStyle.Render(fmt.Sprintf("  ↑ %d more lines above\n", m.reportScroll)))
	} else {
		b.WriteString("\n")
	}

	// Display visible lines
	for i := start; i < end; i++ {
		b.WriteString(m.reportLines[i])
		b.WriteString("\n")
	}

	// Show scroll indicator at bottom if more content
	remaining := totalLines - end
	if remaining > 0 {
		b.WriteString(m.styles.MutedStyle.Render(fmt.Sprintf("  ↓ %d more lines below\n", remaining)))
	} else {
		b.WriteString("\n")
	}

	b.WriteString(footer)
	return b.String()
}

func (m *Model) buildReportLines() []string {
	var lines []string
	nameWidth, sizeWidth := m.reportColumnWidths()

	// Successful items first (no errors at all)
	hasSuccess := false
	for _, result := range m.report.Results {
		if len(result.Errors) == 0 && result.CleanedItems > 0 {
			if !hasSuccess {
				lines = append(lines, m.styles.SuccessStyle.Render("Succeeded:"))
				hasSuccess = true
			}
			size := fmt.Sprintf("%*s", sizeWidth, utils.FormatSize(result.FreedSpace))
			name := padToWidth(truncateToWidth(result.Category.Name, nameWidth, false), nameWidth)
			lines = append(lines, fmt.Sprintf("  %s %s %s", m.styles.SuccessStyle.Render("✓"), name, m.styles.SizeStyle.Render(size)))
		}
	}

	// Partial success items (some succeeded, some failed)
	for _, result := range m.report.Results {
		if len(result.Errors) > 0 && result.CleanedItems > 0 {
			if !hasSuccess {
				lines = append(lines, m.styles.SuccessStyle.Render("Succeeded:"))
				hasSuccess = true
			}
			size := fmt.Sprintf("%*s", sizeWidth, utils.FormatSize(result.FreedSpace))
			name := padToWidth(truncateToWidth(result.Category.Name, nameWidth, false), nameWidth)
			lines = append(lines, fmt.Sprintf("  %s %s %s",
				m.styles.WarningStyle.Render("△"),
				name,
				m.styles.SizeStyle.Render(size)))
		}
	}

	// Failed items
	hasFailed := false
	for _, result := range m.report.Results {
		if len(result.Errors) > 0 {
			if !hasFailed {
				if hasSuccess {
					lines = append(lines, "") // blank line
				}
				lines = append(lines, m.styles.DangerStyle.Render("Failed:"))
				hasFailed = true
			}

			// Show category with error count
			if result.CleanedItems > 0 {
				lines = append(lines, fmt.Sprintf("  %s %s: %s succeeded, %s failed",
					m.styles.WarningStyle.Render("⚠"),
					result.Category.Name,
					m.styles.SuccessStyle.Render(fmt.Sprintf("%d", result.CleanedItems)),
					m.styles.DangerStyle.Render(fmt.Sprintf("%d", len(result.Errors)))))
			} else {
				lines = append(lines, fmt.Sprintf("  %s %s: %s failed",
					m.styles.DangerStyle.Render("✗"),
					result.Category.Name,
					m.styles.DangerStyle.Render(fmt.Sprintf("%d", len(result.Errors)))))
			}

			// Show individual errors (truncate long paths)
			for _, err := range result.Errors {
				displayErr := err
				if len(displayErr) > 60 {
					displayErr = "..." + displayErr[len(displayErr)-57:]
				}
				lines = append(lines, m.styles.MutedStyle.Render(fmt.Sprintf("    └ %s", displayErr)))
			}
		}
	}

	return lines
}

func (m *Model) reportDividerWidth() int {
	width := m.width - 4
	if width < 30 {
		width = 30
	}
	return width
}

func (m *Model) reportColumnWidths() (int, int) {
	return m.nameSizeColumns(4, true)
}
