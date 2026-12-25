package main

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

const minKB = 1024 // smaller items are noise

// row is a catalog item that exists on this Mac.
type row struct {
	item    item
	paths   []string
	kb      int64
	unknown bool // some of it could not be measured
	inUse   bool
}

// blocked is a cache that macOS does not let this terminal read.
func (r row) blocked() bool { return r.unknown && r.kb < minKB }

// locked rows are shown, but cannot be deleted right now.
func (r row) locked() bool { return r.inUse || r.blocked() }

func (a *app) glob(pattern string) []string {
	found, _ := fs.Glob(os.DirFS(a.home), pattern)
	for i := range found {
		found[i] = filepath.Join(a.home, found[i])
	}
	return found
}

// collect finds and measures every catalog item and every other app cache, largest first.
func (a *app) collect(progress func(done, total int)) []row {
	processes, perr := a.processes()
	var rows []row
	var all []string
	for _, i := range catalog {
		var paths []string
		for _, p := range i.patterns {
			for _, f := range a.glob(p) {
				if !slices.Contains(paths, f) {
					paths = append(paths, f)
				}
			}
		}
		if len(paths) > 0 {
			rows = append(rows, row{item: i, paths: paths, inUse: inUse(i, processes, perr)})
			all = append(all, paths...)
		}
	}
	detected, found := a.detect()
	for _, i := range detected {
		rows = append(rows, row{item: i, paths: found[i.id], inUse: inUse(i, processes, perr)})
		all = append(all, found[i.id]...)
	}
	steps := make(chan struct{}, len(all))
	sizes := measure(all, func() {
		steps <- struct{}{}
		if progress != nil {
			progress(len(steps), len(all))
		}
	})
	for n := range rows {
		for _, p := range rows[n].paths {
			rows[n].kb += sizes[p].kb
			rows[n].unknown = rows[n].unknown || !sizes[p].ok
		}
	}
	rows = slices.DeleteFunc(rows, func(r row) bool { return r.item.patterns == nil && r.blocked() })
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].kb > rows[j].kb })
	return rows
}

// outcome says what happened to one row. skipped is set when its app was opened meanwhile.
type outcome struct {
	row     row
	skipped bool
	gone    bool
	errs    []string
}

// deleteRow checks the app and every path again right before deleting.
func (a *app) deleteRow(r row) outcome {
	o := outcome{row: r}
	processes, err := a.processes()
	if inUse(r.item, processes, err) {
		o.skipped = true
		return o
	}
	o.gone = true
	for _, p := range r.paths {
		if err := a.remove(p); err != nil {
			o.errs = append(o.errs, cleanText(fmt.Sprintf("%s: %v", a.short(p), err)))
		}
		if _, err := os.Lstat(p); err == nil {
			o.gone = false
		}
	}
	return o
}

type historyItem struct {
	ID string `json:"id"`
	KB *int64 `json:"kb"`
}

type historyEntry struct {
	Time     string        `json:"time"`
	BeforeKB int64         `json:"before_kb"`
	AfterKB  int64         `json:"after_kb"`
	Items    []historyItem `json:"items"`
}

func (a *app) historyFile() string {
	return filepath.Join(a.home, ".local/share/sapu/history.jsonl")
}

func (a *app) record(before, after diskSpace, items []historyItem) error {
	if items == nil {
		items = []historyItem{}
	}
	if err := os.MkdirAll(filepath.Dir(a.historyFile()), 0o755); err != nil {
		return err
	}
	line, err := json.Marshal(historyEntry{a.now().Format("2006-01-02 15:04"), before.FreeKB, after.FreeKB, items})
	if err != nil {
		return err
	}
	f, err := os.OpenFile(a.historyFile(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(append(line, '\n'))
	return err
}

func deletedItems(outcomes []outcome) []historyItem {
	var items []historyItem
	for _, o := range outcomes {
		if o.gone {
			kb := o.row.kb
			items = append(items, historyItem{o.row.item.id, &kb})
		}
	}
	return items
}

func (a *app) short(p string) string {
	if rel, err := filepath.Rel(a.home, p); err == nil && filepath.IsLocal(rel) {
		return cleanText("~/" + rel)
	}
	return cleanText(p)
}

func size(kb int64) string {
	switch {
	case kb >= 1<<20:
		return fmt.Sprintf("%.1f GB", float64(kb)/(1<<20))
	case kb >= 1<<10:
		return fmt.Sprintf("%.0f MB", float64(kb)/(1<<10))
	}
	return fmt.Sprintf("%d KB", kb)
}

func (r row) amount() string {
	if r.blocked() {
		return "no access"
	}
	return size(r.kb)
}

func total(rows []row) (kb int64) {
	for _, r := range rows {
		kb += r.kb
	}
	return kb
}

func splitIDs(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' })
}
