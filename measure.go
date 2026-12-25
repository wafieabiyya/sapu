//go:build darwin

package main

import (
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"syscall"
)

// sfDataless marks iCloud folders that are not downloaded. Listing one would download it.
const sfDataless = 0x40000000

// slots bounds how many folders are read at the same time, across all measurements.
var slots = make(chan struct{}, 32)

type inode struct {
	dev int32
	ino uint64
}

type walker struct {
	dev    int32
	blocks atomic.Int64
	seen   sync.Map // hard links count once, like du
	wg     sync.WaitGroup
}

func (w *walker) dir(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	entries, err := f.ReadDir(-1)
	f.Close()
	for _, e := range entries {
		p := filepath.Join(path, e.Name())
		var st syscall.Stat_t
		if syscall.Lstat(p, &st) != nil || st.Dev != w.dev {
			continue // gone, unreadable, or on another disk
		}
		if st.Nlink > 1 && !e.IsDir() {
			if _, dup := w.seen.LoadOrStore(inode{st.Dev, st.Ino}, true); dup {
				continue
			}
		}
		w.blocks.Add(st.Blocks)
		if !e.IsDir() || st.Flags&sfDataless != 0 {
			continue
		}
		select {
		case slots <- struct{}{}:
			w.wg.Go(func() {
				defer func() { <-slots }()
				_ = w.dir(p)
			})
		default: // all slots busy, stay on this goroutine
			_ = w.dir(p)
		}
	}
	return err
}

// usage returns the size on disk in KB. ok is false when path itself cannot be read, so an
// unreadable folder never shows up as empty.
func usage(path string) (kb int64, ok bool) {
	var st syscall.Stat_t
	if syscall.Lstat(path, &st) != nil {
		return 0, false
	}
	w := &walker{dev: st.Dev}
	w.blocks.Add(st.Blocks)
	ok = true
	if st.Mode&syscall.S_IFMT == syscall.S_IFDIR {
		ok = w.dir(path) == nil
		w.wg.Wait()
	}
	return (w.blocks.Load() + 1) / 2, ok
}

type measured struct {
	kb int64
	ok bool
}

// measure sizes many paths, a few at a time. step is called after each one.
func measure(paths []string, step func()) map[string]measured {
	out := make(map[string]measured, len(paths))
	var mu sync.Mutex
	var wg sync.WaitGroup
	limit := make(chan struct{}, 4)
	for _, p := range paths {
		limit <- struct{}{}
		wg.Go(func() {
			defer func() { <-limit }()
			kb, ok := usage(p)
			mu.Lock()
			out[p] = measured{kb, ok}
			mu.Unlock()
			if step != nil {
				step()
			}
		})
	}
	wg.Wait()
	return out
}

type diskSpace struct {
	FreeKB  int64 `json:"free_kb"`
	TotalKB int64 `json:"total_kb"`
}

func disk() diskSpace {
	var st syscall.Statfs_t
	if syscall.Statfs("/System/Volumes/Data", &st) != nil && syscall.Statfs("/", &st) != nil {
		return diskSpace{}
	}
	unit := int64(st.Bsize)
	return diskSpace{int64(st.Bavail) * unit / 1024, int64(st.Blocks) * unit / 1024}
}

func ownedByMe(path string) bool {
	var st syscall.Stat_t
	return syscall.Stat(path, &st) == nil && st.Mode&syscall.S_IFMT == syscall.S_IFDIR &&
		int(st.Uid) == os.Geteuid()
}
