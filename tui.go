package main

import (
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

type screen int

const (
	scanning screen = iota
	picking
	confirming
	deleting
	finished
)

var (
	boldStyle   = lipgloss.NewStyle().Bold(true)
	dimStyle    = lipgloss.NewStyle().Faint(true)
	warnStyle   = lipgloss.NewStyle().Foreground(lipgloss.Yellow)
	cursorStyle = lipgloss.NewStyle().Foreground(lipgloss.Cyan).Bold(true)
	goodStyle   = lipgloss.NewStyle().Foreground(lipgloss.Green)
)

type (
	scannedMsg struct {
		rows []row
		disk diskSpace
	}
	deletedMsg outcome
	tickMsg    struct{}
)

// menuModel is the interactive menu: scan, pick, confirm, delete, result.
type menuModel struct {
	app           *app
	screen        screen
	width, height int
	frame         int

	done, total *atomic.Int64 // scan progress, written while scanning

	rows     []row // safe items first, then review items
	picked   map[string]bool
	cursor   int
	disk     diskSpace
	typed    string // what the user typed to confirm review items
	queue    []row
	outcomes []outcome
	stopping bool
	before   diskSpace
	after    diskSpace
	problem  string
}

func newMenu(a *app) *menuModel {
	return &menuModel{app: a, width: 80, height: 24, done: new(atomic.Int64), total: new(atomic.Int64)}
}

func (m *menuModel) scan() tea.Cmd {
	m.screen, m.outcomes, m.problem = scanning, nil, ""
	m.done.Store(0)
	m.total.Store(0)
	return tea.Batch(tick(), func() tea.Msg {
		rows := m.app.collect(func(done, total int) {
			m.done.Store(int64(done))
			m.total.Store(int64(total))
		})
		return scannedMsg{rows, disk()}
	})
}

func tick() tea.Cmd {
	return tea.Tick(100*time.Millisecond, func(time.Time) tea.Msg { return tickMsg{} })
}

func (m *menuModel) Init() tea.Cmd { return m.scan() }

func (m *menuModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tickMsg:
		m.frame++
		if m.screen == scanning || m.screen == deleting {
			return m, tick()
		}
	case scannedMsg:
		m.show(msg)
	case deletedMsg:
		m.outcomes = append(m.outcomes, outcome(msg))
		return m, m.deleteNext()
	case tea.KeyPressMsg:
		return m.key(msg)
	}
	return m, nil
}

func (m *menuModel) show(s scannedMsg) {
	rows := visible(s.rows)
	slices.SortStableFunc(rows, func(a, b row) int { // safe first, size order is kept
		return strings.Compare(string(b.item.level), string(a.item.level))
	})
	first := max(slices.IndexFunc(rows, func(r row) bool { return !r.locked() }), 0)
	m.rows, m.disk, m.picked, m.cursor, m.screen = rows, s.disk, map[string]bool{}, first, picking
	m.pickSafe()
}

// pickSafe selects every safe item that can be deleted. Review items are never picked for you.
func (m *menuModel) pickSafe() {
	for _, r := range m.rows {
		if r.item.level == safe && !r.locked() {
			m.picked[r.item.id] = true
		}
	}
}

func (m *menuModel) selection() []row {
	return slices.DeleteFunc(slices.Clone(m.rows), func(r row) bool { return r.locked() || !m.picked[r.item.id] })
}

func (m *menuModel) needsYes() bool {
	return slices.ContainsFunc(m.selection(), func(r row) bool { return r.item.level == review })
}

func (m *menuModel) key(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := k.String()
	if m.screen == deleting { // never abandon a half-deleted folder: stop after the current item
		if key == "ctrl+c" || key == "q" || key == "esc" {
			m.stopping = true
		}
		return m, nil
	}
	if key == "ctrl+c" {
		return m, tea.Quit
	}
	switch m.screen {
	case scanning:
		if key == "q" || key == "esc" {
			return m, tea.Quit
		}
	case picking:
		return m.pickKey(key)
	case confirming:
		return m.confirmKey(k)
	case finished:
		switch key {
		case "q", "esc", "enter":
			return m, tea.Quit
		case "r":
			return m, m.scan()
		}
	}
	return m, nil
}

func (m *menuModel) pickKey(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "q", "esc":
		return m, tea.Quit
	case "r":
		return m, m.scan()
	case "up", "k":
		m.cursor = max(m.cursor-1, 0)
	case "down", "j":
		m.cursor = min(m.cursor+1, max(len(m.rows)-1, 0))
	case "home", "g":
		m.cursor = 0
	case "end", "G":
		m.cursor = max(len(m.rows)-1, 0)
	case "space", "x":
		if m.cursor < len(m.rows) && !m.rows[m.cursor].locked() {
			id := m.rows[m.cursor].item.id
			m.picked[id] = !m.picked[id]
		}
	case "a":
		m.pickSafe()
	case "n":
		clear(m.picked)
	case "enter":
		if len(m.selection()) > 0 {
			m.screen, m.typed = confirming, ""
		}
	}
	return m, nil
}

func (m *menuModel) confirmKey(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := k.String()
	if key == "esc" {
		m.screen = picking
		return m, nil
	}
	if !m.needsYes() {
		switch key {
		case "y", "Y":
			return m, m.start()
		case "n", "N", "q":
			m.screen = picking
		}
		return m, nil
	}
	switch {
	case key == "enter":
		if strings.EqualFold(strings.TrimSpace(m.typed), "yes") {
			return m, m.start()
		}
		m.typed = ""
	case key == "backspace":
		if m.typed != "" {
			m.typed = m.typed[:len(m.typed)-1]
		}
	case len(k.Text) == 1 && k.Text >= " " && k.Text <= "~" && len(m.typed) < 10:
		m.typed += k.Text
	}
	return m, nil
}

func (m *menuModel) start() tea.Cmd {
	m.queue, m.outcomes, m.stopping = m.selection(), nil, false
	m.before, m.screen = disk(), deleting
	return tea.Batch(tick(), m.deleteNext())
}

func (m *menuModel) deleteNext() tea.Cmd {
	if len(m.queue) == 0 || m.stopping {
		m.after, m.screen = disk(), finished
		if err := m.app.record(m.before, m.after, deletedItems(m.outcomes)); err != nil {
			m.problem = "history not saved: " + cleanText(err.Error())
		}
		return nil
	}
	next := m.queue[0]
	m.queue = m.queue[1:]
	return func() tea.Msg { return deletedMsg(m.app.deleteRow(next)) }
}

func (m *menuModel) View() tea.View {
	var body, footer []string
	focus := 0
	switch m.screen {
	case scanning:
		progress := ""
		if t := m.total.Load(); t > 0 {
			progress = fmt.Sprintf(" %d of %d", m.done.Load(), t)
		}
		body = []string{m.spinner() + " Scanning" + progress}
		footer = []string{"q quit"}
	case picking:
		body, focus = m.list()
		footer = m.pickFooter()
	case confirming:
		body, footer = m.confirmation()
	case deleting:
		body = m.progress()
		footer = []string{"q stop after this item"}
		if m.stopping {
			footer = []string{"Stopping after this item..."}
		}
	case finished:
		body = m.summary()
		footer = []string{"r scan again   q quit"}
	}

	header := []string{boldStyle.Render("sapu"), ""}
	if m.disk.TotalKB > 0 {
		header[0] += fmt.Sprintf("  %s free of %s", size(m.disk.FreeKB), size(m.disk.TotalKB))
	}
	room := max(m.height-len(header)-len(footer)-1, 1)
	if len(body) > room { // keep the cursor in sight
		top := min(max(focus-room/2, 0), len(body)-room)
		below := len(body) - top - room
		body = slices.Clone(body[top : top+room])
		if below > 0 && room > 2 {
			body[room-1] = dimStyle.Render(fmt.Sprintf("  ... %d more below", below+1))
		}
	}
	lines := append(header, body...)
	lines = append(append(lines, ""), footer...)
	for i, l := range lines {
		lines[i] = ansi.Truncate(" "+l, m.width, "…")
	}
	v := tea.NewView(strings.Join(lines, "\n"))
	v.AltScreen = true
	v.WindowTitle = "sapu"
	return v
}

func (m *menuModel) spinner() string {
	return cursorStyle.Render(string([]rune("⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏")[m.frame%10]))
}

func (m *menuModel) list() (lines []string, focus int) {
	if len(m.rows) == 0 {
		return []string{"Nothing worth deleting. Your Mac is already clean."}, 0
	}
	var group level
	for i, r := range m.rows {
		if r.item.level != group {
			if group != "" {
				lines = append(lines, "")
			}
			group = r.item.level
			title := "Safe to delete"
			if group == review {
				title = "Review first"
			}
			lines = append(lines, boldStyle.Render(title))
		}
		box, pointer, flag := "[ ]", "  ", ""
		if m.picked[r.item.id] {
			box = "[x]"
		}
		if r.locked() {
			box, flag = " - ", warnStyle.Render("  in use right now")
			if !r.inUse {
				flag = warnStyle.Render("  needs Full Disk Access")
			}
		}
		line := fmt.Sprintf("%s %-24s %9s", box, r.item.name, r.amount())
		if i == m.cursor {
			pointer, line, focus = "> ", cursorStyle.Render(line), len(lines)
			pointer = cursorStyle.Render(pointer)
		} else if r.locked() {
			line = dimStyle.Render(line)
		}
		lines = append(lines, pointer+line+flag)
	}
	return lines, focus
}

func (m *menuModel) pickFooter() []string {
	keys := dimStyle.Render("↑↓ move  space select  a all safe  n none  enter delete  r rescan  q quit")
	if len(m.rows) == 0 {
		return []string{dimStyle.Render("r rescan  q quit")}
	}
	r := m.rows[m.cursor]
	where := m.app.short(r.paths[0])
	if n := len(r.paths) - 1; n > 0 {
		where += fmt.Sprintf(" and %d more", n)
	}
	s := m.selection()
	return []string{r.item.note, dimStyle.Render(where), "",
		boldStyle.Render(fmt.Sprintf("Selected: %d %s, %s", len(s), plural(len(s), "item"), size(total(s)))), keys}
}

func plural(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}

func (m *menuModel) confirmation() (body, footer []string) {
	s := m.selection()
	body = append(body, boldStyle.Render(fmt.Sprintf("Permanently delete %s?", size(total(s)))), "")
	for _, r := range s {
		line := fmt.Sprintf("  %-24s %9s", r.item.name, r.amount())
		if r.item.level == review {
			line += "  " + warnStyle.Render(r.item.note)
		}
		body = append(body, line)
	}
	if m.needsYes() {
		return body, []string{"This cannot be undone. Type " + boldStyle.Render("yes") + " and press enter: " + m.typed + "█",
			dimStyle.Render("esc go back")}
	}
	return body, []string{"This cannot be undone.", dimStyle.Render("y delete  esc go back")}
}

func (m *menuModel) results() (lines []string) {
	for _, o := range m.outcomes {
		mark := goodStyle.Render("✓")
		if o.skipped || len(o.errs) > 0 {
			mark = warnStyle.Render("!")
		}
		lines = append(lines, mark+" "+o.String())
		for _, e := range o.errs {
			lines = append(lines, "    "+warnStyle.Render(e))
		}
	}
	return lines
}

func (m *menuModel) progress() []string {
	left := len(m.queue) + 1
	return append(m.results(), fmt.Sprintf("%s Deleting, %d to go", m.spinner(), left))
}

func (m *menuModel) summary() []string {
	lines := []string{boldStyle.Render(fmt.Sprintf("Free space: %s before, %s after",
		size(m.before.FreeKB), size(m.after.FreeKB))), ""}
	lines = append(lines, m.results()...)
	if m.stopping {
		lines = append(lines, "", "Stopped early, the rest was not touched.")
	}
	if m.problem != "" {
		lines = append(lines, "", warnStyle.Render(m.problem))
	}
	return lines
}

func (a *app) menu() int {
	final, err := tea.NewProgram(newMenu(a), tea.WithInput(a.in), tea.WithOutput(a.out)).Run()
	if err != nil {
		a.println("The menu could not start: " + cleanText(err.Error()))
		a.println("Use the plain commands instead: sapu scan, sapu clean")
		return 1
	}
	m := final.(*menuModel)
	if m.screen != finished { // the menu clears its screen, so leave the result behind
		return 0
	}
	code := 0
	for _, o := range m.outcomes {
		a.println("  " + o.String())
		for _, e := range o.errs {
			a.println(a.warn("    " + e))
			code = 1
		}
	}
	a.printf("Free space: %s before, %s after\n", size(m.before.FreeKB), a.bold(size(m.after.FreeKB)))
	return code
}
