package utils

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

// newTestMixedDir has every entry kind a scan meets and enough entries to need
// more than one bulk read.
func newTestMixedDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for i := range 1500 {
		name := filepath.Join(dir, fmt.Sprintf("long-enough-name-to-fill-the-buffer-%04d", i))
		require.NoError(t, os.WriteFile(name, make([]byte, i%7), 0o644))
	}
	require.NoError(t, os.WriteFile(filepath.Join(dir, ".DS_Store"), make([]byte, 50), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "\ud55c\uae00 \U0001f9f9"), make([]byte, 11), 0o644))
	require.NoError(t, os.Link(filepath.Join(dir, ".DS_Store"), filepath.Join(dir, "hardlink")))
	require.NoError(t, os.Symlink("/", filepath.Join(dir, "dir-link")))
	require.NoError(t, os.Symlink("missing", filepath.Join(dir, "broken-link")))
	require.NoError(t, unix.Mkfifo(filepath.Join(dir, "fifo"), 0o644))
	require.NoError(t, os.Mkdir(filepath.Join(dir, "sub"), 0o755))
	return dir
}

func TestReadBulk_MatchesReadEach(t *testing.T) {
	dir := newTestMixedDir(t)
	w := &dirWalk{newest: true, opts: sizeOpts{ignoreNames: map[string]bool{".DS_Store": true}}}
	file, err := os.Open(dir)
	require.NoError(t, err)
	defer file.Close()

	bulk, ok := w.readBulk(file, dir+"/", make([]byte, dirBufferSize))
	if !ok {
		t.Skip("bulk reads need darwin and cgo")
	}
	_, err = file.Seek(0, 0)
	require.NoError(t, err)
	each := w.readEach(file, dir+"/")

	assert.Equal(t, each.stats.Size, bulk.stats.Size)
	assert.Equal(t, each.stats.FileCount, bulk.stats.FileCount)
	assert.True(t, each.stats.ModifiedAt.Equal(bulk.stats.ModifiedAt))
	assert.Equal(t, []string{filepath.Join(dir, "sub")}, bulk.subDirs)
	assert.Equal(t, each.subDirs, bulk.subDirs)
}

func TestGetDirStats_ConcurrentWalks_KeepTotalsApart(t *testing.T) {
	const walks = 20
	roots := make([]string, walks)
	for i := range roots {
		roots[i] = t.TempDir()
		for j := range 5 {
			dir := filepath.Join(roots[i], fmt.Sprint(j), "nested")
			require.NoError(t, os.MkdirAll(dir, 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(dir, "file"), make([]byte, i+1), 0o644))
		}
	}

	var wg sync.WaitGroup
	sizes := make([]int64, walks)
	for i, root := range roots {
		wg.Go(func() { sizes[i], _ = GetDirSize(root) })
	}
	wg.Wait()

	for i, size := range sizes {
		assert.Equal(t, int64(5*(i+1)), size)
	}
}

func newTestAgedDir(t *testing.T, modified time.Time) string {
	t.Helper()
	root := t.TempDir()
	file := filepath.Join(root, "a", "b", "file")
	require.NoError(t, os.MkdirAll(filepath.Dir(file), 0o755))
	require.NoError(t, os.WriteFile(file, make([]byte, 10), 0o644))
	require.NoError(t, os.Chtimes(file, modified, modified))
	old := time.Now().AddDate(0, 0, -30)
	require.NoError(t, os.Chtimes(root, old, old))
	return root
}

func TestGetDirStats_WithModifiedBefore_StopsAtRecentFile(t *testing.T) {
	root := newTestAgedDir(t, time.Now())

	_, err := GetDirStats(root, WithModifiedBefore(time.Now().AddDate(0, 0, -7)))

	assert.ErrorIs(t, err, ErrModifiedSince)
}

func TestGetDirStats_WithModifiedBefore_MeasuresOlderTree(t *testing.T) {
	root := newTestAgedDir(t, time.Now().AddDate(0, 0, -8))

	stats, err := GetDirStats(root, WithModifiedBefore(time.Now().AddDate(0, 0, -7)))

	require.NoError(t, err)
	assert.Equal(t, int64(10), stats.Size)
}
