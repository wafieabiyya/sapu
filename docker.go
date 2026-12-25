package main

import (
	"os"
	"strings"
	"time"
)

// dockerHost is the endpoint in use. It can be a remote server, not this Mac.
func (a *app) dockerHost() string {
	if h := os.Getenv("DOCKER_HOST"); h != "" {
		return h
	}
	out, _ := a.docker(time.Minute, "context", "inspect", "--format", "{{.Endpoints.docker.Host}}")
	return strings.TrimSpace(out)
}

func (a *app) dockerReport(prune, yes bool) int {
	if a.docker == nil {
		a.println("Docker is not installed.")
		return 0
	}
	if host := a.dockerHost(); !strings.HasPrefix(host, "unix://") {
		if host == "" {
			host = "an unknown host"
		}
		a.printf("Docker points to %s, not to this Mac. Nothing was read or deleted.\n", cleanText(host))
		return 2
	}
	usage, err := a.docker(time.Minute, "system", "df")
	if err != nil {
		a.println("Docker is not running. Open Docker Desktop and try again.")
		return 1
	}
	a.println(strings.TrimRight(usage, "\n"))
	dangling, _ := a.docker(time.Minute, "images", "-f", "dangling=true", "-q")
	listing, _ := a.docker(time.Minute, "images", "--no-trunc", "--format",
		"{{.ID}}\t{{.Repository}}:{{.Tag}}\t{{.Size}}\t{{.CreatedSince}}")
	containers, _ := a.docker(time.Minute, "ps", "-aq")
	used := map[string]bool{} // match by ID, one image can have several names
	if ids := strings.Fields(containers); len(ids) > 0 {
		out, _ := a.docker(time.Minute, append([]string{"inspect", "--format", "{{.Image}}"}, ids...)...)
		for _, id := range strings.Fields(out) {
			used[id] = true
		}
	}
	title := false
	for line := range strings.Lines(listing) {
		f := strings.Split(strings.TrimSpace(line), "\t")
		if len(f) != 4 || used[f[0]] || strings.Contains(f[1], "<none>") {
			continue
		}
		if !title {
			a.printf("\n%s (report only, a project may still need them):\n", a.bold("Images without a container"))
			title = true
		}
		a.printf("  %9s  %-15s %s\n", f[2], f[3], cleanText(f[1]))
	}
	unique := map[string]bool{}
	for _, id := range strings.Fields(dangling) {
		unique[id] = true
	}
	a.printf("\nDangling images: %d\n", len(unique))
	a.println("Volumes are never touched, they may hold databases.")
	if !prune {
		a.println(a.dim("Delete dangling images and the build cache with: sapu docker --prune"))
		return 0
	}
	if !yes && !a.confirm("\nDelete dangling images and the whole build cache?") {
		a.println("Cancelled.")
		return 1
	}
	before, code := disk(), 0
	for _, args := range [][]string{{"image", "prune", "-f"}, {"builder", "prune", "-af"}} {
		out, err := a.docker(10*time.Minute, args...)
		result := "failed"
		if err == nil {
			lines := strings.Split(strings.TrimSpace(out), "\n")
			result = cleanText(strings.Join(strings.Fields(lines[len(lines)-1]), " "))
		} else {
			code = 1
		}
		a.printf("  %s %s: %s\n", args[0], args[1], result)
	}
	a.sleep(5 * time.Second) // Docker Desktop needs a moment to shrink its disk file
	after := disk()
	if err := a.record(before, after, []historyItem{{ID: "docker"}}); err != nil {
		a.println(a.warn("  history not saved: " + cleanText(err.Error())))
	}
	a.printf("Free space: %s before, %s after\n", size(before.FreeKB), size(after.FreeKB))
	return code
}
