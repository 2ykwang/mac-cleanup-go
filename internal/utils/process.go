package utils

import (
	"slices"

	"github.com/2ykwang/mac-cleanup-go/internal/logger"
)

// maxProcessName is MAXCOMLEN. The kernel cuts longer process names to it.
const maxProcessName = 16

var processNames = listProcessNames

// IsProcessRunning reports whether a process with the given name is currently running.
// Names that match in the first maxProcessName bytes count as the same process.
var IsProcessRunning = func(name string) bool {
	if name == "" {
		return false
	}
	names, err := processNames()
	if err != nil {
		logger.Warn("process list failed", "error", err)
		return false
	}
	return slices.Contains(names, name[:min(len(name), maxProcessName)])
}
