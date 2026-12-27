package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/2ykwang/mac-cleanup-go/internal/target"
	"github.com/2ykwang/mac-cleanup-go/internal/types"
	"github.com/2ykwang/mac-cleanup-go/internal/utils"
)

func stubDockerInstalled(t *testing.T, installed bool) {
	t.Helper()
	original := utils.CommandExists
	t.Cleanup(func() { utils.CommandExists = original })
	utils.CommandExists = func(_ string) bool { return installed }
}

func newTestCheckedMsg(id string, available bool) targetCheckedMsg {
	return targetCheckedMsg{target: testTarget{category: types.Category{ID: id, Name: id}}, available: available}
}

func TestHandleTargetChecked_HintsDocker_WhenInstalledButSilent(t *testing.T) {
	stubDockerInstalled(t, true)
	m := newTestModel()

	m.handleTargetChecked(newTestCheckedMsg("docker", false))

	assert.True(t, m.dockerUnreachable)
}

func TestHandleTargetChecked_NoDockerHint_WhenAvailable(t *testing.T) {
	stubDockerInstalled(t, true)
	m := newTestModel()

	m.handleTargetChecked(newTestCheckedMsg("docker", true))

	assert.False(t, m.dockerUnreachable)
}

func TestHandleTargetChecked_NoDockerHint_WhenNotInstalled(t *testing.T) {
	stubDockerInstalled(t, false)
	m := newTestModel()

	m.handleTargetChecked(newTestCheckedMsg("docker", false))

	assert.False(t, m.dockerUnreachable)
}

func TestHandleTargetChecked_ScansWithoutWaitingForOtherChecks(t *testing.T) {
	m := newTestModel()
	m.scanning = true
	m.scanUnchecked = 2

	cmd := m.handleTargetChecked(newTestCheckedMsg("npm", true))

	require.NotNil(t, cmd)
	assert.IsType(t, scanResultMsg{}, cmd())
	assert.Len(t, m.results, 1)
}

func TestHandleScanResult_KeepsScanning_WhileChecksRun(t *testing.T) {
	m := newTestModel()
	m.scanning = true
	m.scanUnchecked = 2
	m.handleTargetChecked(newTestCheckedMsg("npm", true))

	m.handleScanResult(newTestSizedResult("npm", 10))

	assert.True(t, m.scanning)
}

func TestHandleTargetChecked_FinishesScan_WhenLastCheckFails(t *testing.T) {
	m := newTestModel()
	m.scanning = true
	m.scanUnchecked = 2
	m.handleTargetChecked(newTestCheckedMsg("npm", true))
	m.handleScanResult(newTestSizedResult("npm", 10))

	m.handleTargetChecked(newTestCheckedMsg("yarn", false))

	assert.False(t, m.scanning)
	assert.Len(t, m.results, 1)
}

func TestStartRescan_KeepsSavedExclusions(t *testing.T) {
	m := newTestModel()
	m.registry = target.NewRegistry()
	m.userConfig.SetExcludedPaths("npm", []string{"/keep"})

	m.startRescanCmd()

	assert.True(t, m.isExcluded("npm", "/keep"))
}

func newTestScanningModel(ids ...string) *Model {
	m := newTestModel()
	m.scanning = true
	m.scanTotal = len(ids)
	for _, id := range ids {
		r := types.NewScanResult(types.Category{ID: id, Name: id})
		m.results = append(m.results, r)
		m.resultMap[id] = r
	}
	return m
}

func newTestSizedResult(id string, size int64) *types.ScanResult {
	r := types.NewScanResult(types.Category{ID: id, Name: id})
	if size > 0 {
		r.Items = []types.CleanableItem{{Path: "/" + id, Size: size}}
		r.TotalSize = size
	}
	return r
}

func TestHandleScanResult_CursorFollowsRow_WhenReordered(t *testing.T) {
	m := newTestScanningModel("a", "b", "c")
	m.handleListKey(tea.KeyPressMsg{Code: tea.KeyDown})

	m.handleScanResult(newTestSizedResult("c", 10))

	assert.Equal(t, "b", m.results[m.cursor].Category.ID)
}

func TestHandleScanResult_ClampsCursor_WhenEmptyTargetsDrop(t *testing.T) {
	m := newTestScanningModel("a", "b")
	m.handleListKey(tea.KeyPressMsg{Code: tea.KeyDown})

	m.handleScanResult(newTestSizedResult("a", 10))
	m.handleScanResult(newTestSizedResult("b", 0))

	require.Len(t, m.results, 1)
	assert.Equal(t, 0, m.cursor)
}

func TestUpdate_IgnoresAnswersFromEarlierScan(t *testing.T) {
	m := newTestModel()
	m.registry = target.NewRegistry()
	m.registry.Register(testTarget{category: types.Category{ID: "docker"}})
	m.registry.Register(testTarget{category: types.Category{ID: "docker-volumes"}})
	m.scanning = true
	m.startScan()
	staleCheck := newTestCheckedMsg("docker", true)
	staleCheck.scanID = m.scanID
	staleResult := scanResultMsg{scanID: m.scanID, result: types.NewScanResult(types.Category{ID: "docker"})}

	m.startRescanCmd()
	_, cmd := m.Update(staleCheck)
	m.Update(staleResult)

	assert.Nil(t, cmd)
	assert.Empty(t, m.results)
	assert.Equal(t, 2, m.scanUnchecked)
	assert.True(t, m.scanning)
}
