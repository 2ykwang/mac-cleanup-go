package utils

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
)

func stubProcessNames(t *testing.T, names []string, err error) {
	t.Helper()
	original := processNames
	t.Cleanup(func() { processNames = original })
	processNames = func() ([]string, error) { return names, err }
}

func TestIsProcessRunning_ReturnsTrue_WhenNameMatches(t *testing.T) {
	stubProcessNames(t, []string{"launchd", "Xcode"}, nil)

	assert.True(t, IsProcessRunning("Xcode"))
}

func TestIsProcessRunning_ReturnsFalse_WhenOnlyPartOfNameMatches(t *testing.T) {
	stubProcessNames(t, []string{"XcodeHelper"}, nil)

	assert.False(t, IsProcessRunning("Xcode"))
}

func TestIsProcessRunning_MatchesNameCutByKernel(t *testing.T) {
	stubProcessNames(t, []string{"CoreSimulatorBri"}, nil)

	assert.True(t, IsProcessRunning("CoreSimulatorBridge"))
}

func TestIsProcessRunning_ReturnsFalse_WhenListFails(t *testing.T) {
	stubProcessNames(t, nil, errors.New("sysctl failed"))

	assert.False(t, IsProcessRunning("Xcode"))
}

func TestIsProcessRunning_ReturnsFalse_WhenNameEmpty(t *testing.T) {
	stubProcessNames(t, []string{""}, nil)

	assert.False(t, IsProcessRunning(""))
}
