package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// cleanText drops terminal escape codes and other invisible characters from file names.
func cleanText(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return '?'
	}, s)
}

func output(timeout time.Duration, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).Output()
	return string(out), err
}

func runningProcesses() ([]string, error) {
	out, err := output(15*time.Second, "/bin/ps", "-axo", "pid=,command=")
	if err != nil {
		return nil, err
	}
	own := map[string]bool{strconv.Itoa(os.Getpid()): true, strconv.Itoa(os.Getppid()): true}
	var list []string
	for line := range strings.Lines(out) {
		pid, command, found := strings.Cut(strings.TrimSpace(line), " ")
		if found && !own[pid] {
			list = append(list, strings.TrimSpace(command))
		}
	}
	return list, nil
}

// inUse fails closed: without a process list, every item tied to an app counts as in use.
func inUse(i item, processes []string, err error) bool {
	if i.process == nil {
		return false
	}
	if err != nil {
		return true
	}
	for _, p := range processes {
		if i.process.MatchString(p) {
			return true
		}
	}
	return false
}

var mountLine = regexp.MustCompile(`(?m)^.+? on (/.*) \([^()]*\)$`)

func mountPoints() ([]string, error) {
	out, err := output(15*time.Second, "/sbin/mount")
	if err != nil {
		return nil, err
	}
	var points []string
	for _, m := range mountLine.FindAllStringSubmatch(out, -1) {
		points = append(points, m[1])
	}
	return points, nil
}

// mayDelete refuses everything that is not a plain cache or catalog folder inside home.
func (a *app) mayDelete(path string) (rel string, err error) {
	rel, err = filepath.Rel(a.home, path)
	if err != nil || !filepath.IsLocal(rel) || !(inCatalog(rel) || isAppCache(rel)) {
		return "", errors.New("not a location sapu cleans")
	}
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("it is a symlink")
	}
	home, err := filepath.EvalSymlinks(a.home)
	if err != nil {
		return "", err
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	if real != filepath.Join(home, rel) {
		return "", errors.New("a parent folder is a symlink")
	}
	mounts, err := a.mounts()
	if err != nil || len(mounts) == 0 {
		return "", errors.New("cannot tell whether another disk is mounted inside")
	}
	for _, m := range mounts {
		if m == real || strings.HasPrefix(m, real+"/") {
			return "", errors.New("another disk is mounted inside")
		}
	}
	return rel, nil
}

// remove deletes one path. os.Root keeps the deletion inside home even if a folder is
// swapped for a symlink while it runs.
func (a *app) remove(path string) error {
	rel, err := a.mayDelete(path)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(a.home)
	if err != nil {
		return err
	}
	defer root.Close()
	return root.RemoveAll(rel)
}

// readSmall returns a regular file, or "" for anything missing, huge or special.
func readSmall(path string) string {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 5_000_000 {
		return ""
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(b)
}
