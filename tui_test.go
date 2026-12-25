package main

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// drive runs a command and everything that follows from it, except the spinner.
func drive(m *menuModel, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	switch msg := cmd().(type) {
	case nil, tickMsg, tea.QuitMsg:
	case tea.BatchMsg:
		for _, c := range msg {
			drive(m, c)
		}
	default:
		_, next := m.Update(msg)
		drive(m, next)
	}
}

func press(m *menuModel, keys ...string) (last tea.Cmd) {
	special := map[string]rune{"enter": tea.KeyEnter, "esc": tea.KeyEscape, "up": tea.KeyUp,
		"down": tea.KeyDown, "backspace": tea.KeyBackspace}
	for _, k := range keys {
		msg := tea.KeyPressMsg{Text: k, Code: []rune(k)[0]}
		if code, ok := special[k]; ok {
			msg = tea.KeyPressMsg{Code: code}
		} else if k == "space" {
			msg = tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
		}
		_, last = m.Update(msg)
		drive(m, last)
	}
	return last
}

func openMenu(b *box) *menuModel {
	m := newMenu(b.app)
	drive(m, m.Init())
	if m.screen != picking {
		b.t.Fatalf("menu did not open, screen %d", m.screen)
	}
	return m
}

func ids(rows []row) string {
	var s []string
	for _, r := range rows {
		s = append(s, r.item.id)
	}
	return strings.Join(s, ",")
}

func moveTo(m *menuModel, id string) {
	m.cursor = 0
	for m.rows[m.cursor].item.id != id {
		press(m, "down")
	}
}

func TestMenuPicksOnlySafeItemsByItself(t *testing.T) {
	b := newBox(t)
	b.fill(".android/avd", 9000)
	b.fill(".npm/_cacache", 3000)
	b.fill("Library/Caches/Google/Chrome", 2000)
	b.processes = []string{"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"}
	m := openMenu(b)
	if got := ids(m.rows); got != "npm,chrome,android-emulator" {
		t.Errorf("order: %s", got)
	}
	if got := ids(m.selection()); got != "npm" {
		t.Errorf("selected: %s", got)
	}
	moveTo(m, "chrome")
	press(m, "space", "a")
	if got := ids(m.selection()); got != "npm" {
		t.Errorf("an app in use was selected: %s", got)
	}
	b.has(ansi.Strip(m.View().Content), "in use right now", "Selected: 1 item, 3 MB")
}

func TestMenuDeletesAfterY(t *testing.T) {
	b := newBox(t)
	npm := b.fill(".npm/_cacache", 2048)
	m := openMenu(b)
	press(m, "enter", "esc", "enter", "n", "enter", "enter", "x")
	b.kept(npm)
	press(m, "y")
	b.gone(npm)
	if m.screen != finished {
		t.Fatalf("screen %d", m.screen)
	}
	b.has(ansi.Strip(m.View().Content), "Free space:", "npm cache", "done")
	_, out := b.cli("history")
	b.has(out, "npm")
}

func TestMenuReviewItemsNeedTheWordYes(t *testing.T) {
	b := newBox(t)
	avd := b.fill(".android/avd", 2048)
	m := openMenu(b)
	press(m, "enter") // nothing selected, nothing happens
	if m.screen != picking {
		t.Fatal("confirmation opened without a selection")
	}
	press(m, "space", "enter", "y", "enter", "n", "o", "enter")
	b.kept(avd)
	press(m, "y", "e", "x", "backspace", "s", "enter")
	b.gone(avd)
}

func TestMenuSkipsAnAppOpenedWhileConfirming(t *testing.T) {
	b := newBox(t)
	chrome := b.fill("Library/Caches/Google/Chrome", 2048)
	m := openMenu(b)
	press(m, "enter")
	b.processes = []string{"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"}
	press(m, "y")
	b.kept(chrome)
	b.has(ansi.Strip(m.View().Content), "skipped, just opened")
}

func TestMenuStopsAfterTheCurrentItem(t *testing.T) {
	b := newBox(t)
	npm, uv := b.fill(".npm/_cacache", 4096), b.fill(".cache/uv", 2048)
	m := openMenu(b)
	press(m, "enter")
	_, cmd := m.Update(tea.KeyPressMsg{Code: 'y', Text: "y"})
	_, quit := m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	if quit != nil {
		t.Error("ctrl+c must not abandon a running delete")
	}
	drive(m, cmd)
	b.gone(npm)
	b.kept(uv)
	b.has(ansi.Strip(m.View().Content), "Stopped early")
}

func TestMenuFitsAnyWindow(t *testing.T) {
	b := newBox(t)
	for _, i := range catalog {
		b.fill(strings.ReplaceAll(i.patterns[0], "*", "x"), 1100)
	}
	m := openMenu(b)
	press(m, "a")
	for _, s := range [][2]int{{80, 24}, {40, 12}, {20, 6}, {200, 60}, {1, 1}} {
		m.Update(tea.WindowSizeMsg{Width: s[0], Height: s[1]})
		for _, sc := range []screen{scanning, picking, confirming, deleting, finished} {
			m.screen = sc
			for m.cursor = range m.rows {
				lines := strings.Split(m.View().Content, "\n")
				if s[1] >= 12 && len(lines) > s[1] {
					t.Fatalf("screen %d is %d lines in a %v window", sc, len(lines), s)
				}
				for _, l := range lines {
					if ansi.StringWidth(l) > s[0] {
						t.Fatalf("line too wide for %v: %q", s, l)
					}
				}
				if s[1] >= 12 && sc == picking && !strings.Contains(ansi.Strip(m.View().Content), "> [") {
					t.Fatalf("cursor %d is out of sight in %v", m.cursor, s)
				}
			}
			m.cursor = 0
		}
	}
}

func TestMenuWithNothingToDelete(t *testing.T) {
	b := newBox(t)
	m := openMenu(b)
	press(m, "down", "up", "space", "a", "end", "enter", "G", "g")
	b.has(ansi.Strip(m.View().Content), "Nothing worth deleting")
	if cmd := press(m, "q"); cmd == nil {
		t.Error("q must quit")
	}
}
