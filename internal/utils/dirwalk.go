package utils

import (
	"os"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	"github.com/2ykwang/mac-cleanup-go/internal/logger"
)

const (
	// dirPoolMax caps concurrent directory reads in one pool. The kernel
	// serializes much of this work, so more readers add lock contention, not speed.
	dirPoolMax    = 8
	dirBufferSize = 64 << 10
)

// dirWalk sums one directory tree. dirPool.mu guards stats.
type dirWalk struct {
	opts    sizeOpts
	newest  bool
	stats   DirStats
	pending sync.WaitGroup
}

type dirJob struct {
	walk *dirWalk
	path string
}

// dirPool runs every walk on one set of workers. They take the newest directory
// first, which keeps the queue short.
type dirPool struct {
	mu      sync.Mutex
	queue   []dirJob
	workers int
}

// Mounted volumes get their own pool: a network drive that stops responding
// blocks every worker that reads it.
var sharedDirPool, volumeDirPool dirPool

func dirPoolFor(path string) *dirPool {
	if strings.HasPrefix(path, "/Volumes/") {
		return &volumeDirPool
	}
	return &sharedDirPool
}

func (p *dirPool) run(w *dirWalk, root string) {
	p.mu.Lock()
	p.push(w, root)
	p.mu.Unlock()
	w.pending.Wait()
}

// push queues dirs and starts workers for them. The caller holds p.mu.
func (p *dirPool) push(w *dirWalk, dirs ...string) {
	w.pending.Add(len(dirs))
	for _, dir := range dirs {
		p.queue = append(p.queue, dirJob{walk: w, path: dir})
	}
	for range min(len(dirs), min(DefaultWorkers(), dirPoolMax)-p.workers) {
		p.workers++
		go p.work()
	}
}

func (p *dirPool) work() {
	buf := make([]byte, dirBufferSize)
	p.mu.Lock()
	defer p.mu.Unlock()
	for len(p.queue) > 0 {
		last := len(p.queue) - 1
		w, dir := p.queue[last].walk, p.queue[last].path
		p.queue = p.queue[:last]
		if !w.opts.tooRecent(w.stats.ModifiedAt) {
			p.mu.Unlock()
			read := w.read(dir, buf)
			p.mu.Lock()
			w.stats.Size += read.stats.Size
			w.stats.FileCount += read.stats.FileCount
			w.stats.updateNewest(read.stats.ModifiedAt)
			p.push(w, read.subDirs...)
		}
		w.pending.Done()
	}
	p.workers--
}

type dirRead struct {
	stats   DirStats
	subDirs []string
}

func (w *dirWalk) read(dir string, buf []byte) dirRead {
	file, err := os.Open(dir)
	if err != nil {
		logger.Debug("directory size open failed", "path", dir, "error", err)
		return dirRead{}
	}
	defer func() { _ = file.Close() }()

	prefix := strings.TrimSuffix(dir, "/") + "/"
	if read, ok := w.readBulk(file, prefix, buf); ok {
		return read
	}
	return w.readEach(file, prefix)
}

func (w *dirWalk) add(read *dirRead, name string, size int64, modified time.Time) {
	if w.newest {
		read.stats.updateNewest(modified)
	}
	if !w.opts.ignoreNames[name] {
		read.stats.Size += size
		read.stats.FileCount++
	}
}

// readEach lists a directory and stats its entries one by one. Symlinks count
// as themselves, which also avoids cycles.
func (w *dirWalk) readEach(file *os.File, prefix string) dirRead {
	var read dirRead
	entries, err := file.ReadDir(-1)
	if err != nil {
		logger.Debug("directory size read failed", "path", prefix, "error", err)
	}
	failed := 0
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() {
			read.subDirs = append(read.subDirs, prefix+name)
			continue
		}
		var stat unix.Stat_t
		if err := unix.Fstatat(int(file.Fd()), name, &stat, unix.AT_SYMLINK_NOFOLLOW); err != nil {
			failed++
			continue
		}
		if stat.Mode&unix.S_IFMT == unix.S_IFDIR {
			read.subDirs = append(read.subDirs, prefix+name)
			continue
		}
		w.add(&read, name, stat.Size, time.Unix(stat.Mtim.Unix()))
	}
	if failed > 0 {
		logger.Debug("directory size stat skipped", "path", prefix, "errors", failed)
	}
	return read
}
