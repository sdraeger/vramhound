package tui

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"vramhound/internal/attrib"
	"vramhound/internal/probe"
)

type ScanFunc func(context.Context, string, string) (probe.Snapshot, []attrib.ResourceClaim, error)

type model struct {
	ctx      context.Context
	cfgPath  string
	stateDir string
	interval time.Duration
	scan     ScanFunc

	width    int
	height   int
	scanning bool
	quitting bool

	scanStarted    time.Time
	showScanStatus bool
	spinnerIndex   int

	snapshot probe.Snapshot
	claims   []attrib.ResourceClaim
	err      error
	duration time.Duration
}

type scanMsg struct {
	snapshot probe.Snapshot
	claims   []attrib.ResourceClaim
	err      error
	duration time.Duration
}

type tickMsg time.Time

type animationMsg time.Time

type revealScanMsg struct {
	started time.Time
}

const (
	animationInterval = 120 * time.Millisecond
	scanRevealDelay   = 250 * time.Millisecond
)

var spinnerFrames = []string{"-", "\\", "|", "/"}

var (
	titleStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("15")).
			Background(lipgloss.Color("62")).
			Padding(0, 1)
	subtleStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("245"))
	spinnerStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("39")).Bold(true)
	errorStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("203")).Bold(true)
	headerStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("39")).Bold(true)
	cardStyle    = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color("238")).
			Padding(0, 1)
)

func Run(ctx context.Context, cfgPath, stateDir string, interval time.Duration, scan ScanFunc) error {
	if interval <= 0 {
		interval = 30 * time.Second
	}
	program := tea.NewProgram(model{
		ctx:            ctx,
		cfgPath:        cfgPath,
		stateDir:       stateDir,
		interval:       interval,
		scan:           scan,
		scanning:       true,
		scanStarted:    time.Now(),
		showScanStatus: true,
	}, tea.WithAltScreen(), tea.WithContext(ctx))
	_, err := program.Run()
	if errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}

func (m model) Init() tea.Cmd {
	return tea.Batch(m.scanCmd(), animationCmd())
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.String() {
		case "q", "esc", "ctrl+c":
			m.quitting = true
			return m, tea.Quit
		case "r":
			if !m.scanning {
				return m.startScan(true)
			}
		}
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
	case scanMsg:
		m.scanning = false
		m.showScanStatus = false
		m.snapshot = msg.snapshot
		m.claims = msg.claims
		m.err = msg.err
		m.duration = msg.duration
		return m, tickCmd(m.interval)
	case tickMsg:
		if !m.scanning {
			return m.startScan(false)
		}
	case animationMsg:
		if m.scanning {
			m.spinnerIndex = (m.spinnerIndex + 1) % len(spinnerFrames)
			return m, animationCmd()
		}
	case revealScanMsg:
		if m.scanning && m.scanStarted.Equal(msg.started) {
			m.showScanStatus = true
		}
	}
	return m, nil
}

func (m model) View() string {
	if m.quitting {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s\n\n", titleStyle.Render("VRAMHound"), subtleStyle.Render("q quit  r refresh"))
	if m.err != nil {
		fmt.Fprintf(&b, "%s\n\n", errorStyle.Render("last scan failed: "+m.err.Error()))
	}
	fmt.Fprintf(&b, "%s\n\n", m.summary())
	fmt.Fprintf(&b, "%s\n", headerStyle.Render("Node Inventory"))
	fmt.Fprintf(&b, "%s\n\n", m.nodeInventory())
	fmt.Fprintf(&b, "%s\n", headerStyle.Render("Resource Claims"))
	fmt.Fprintf(&b, "%s\n\n", m.claimTable())
	if warnings := m.warningList(); warnings != "" {
		fmt.Fprintf(&b, "%s\n%s\n\n", headerStyle.Render("Warnings"), warnings)
	}
	fmt.Fprintf(&b, "%s\n", subtleStyle.Render(m.footer()))
	return b.String()
}

func (m model) scanCmd() tea.Cmd {
	return func() tea.Msg {
		start := time.Now()
		snapshot, claims, err := m.scan(m.ctx, m.cfgPath, m.stateDir)
		return scanMsg{
			snapshot: snapshot,
			claims:   claims,
			err:      err,
			duration: time.Since(start),
		}
	}
}

func tickCmd(interval time.Duration) tea.Cmd {
	return tea.Tick(interval, func(t time.Time) tea.Msg {
		return tickMsg(t)
	})
}

func animationCmd() tea.Cmd {
	return tea.Tick(animationInterval, func(t time.Time) tea.Msg {
		return animationMsg(t)
	})
}

func revealScanCmd(started time.Time) tea.Cmd {
	return tea.Tick(scanRevealDelay, func(time.Time) tea.Msg {
		return revealScanMsg{started: started}
	})
}

func (m model) startScan(showImmediately bool) (model, tea.Cmd) {
	m.scanning = true
	m.scanStarted = time.Now()
	m.showScanStatus = showImmediately || m.snapshot.Timestamp.IsZero()
	cmds := []tea.Cmd{m.scanCmd(), animationCmd()}
	if !m.showScanStatus {
		cmds = append(cmds, revealScanCmd(m.scanStarted))
	}
	return m, tea.Batch(cmds...)
}

func (m model) summary() string {
	nodeCount := len(m.snapshot.Nodes)
	gpuCount := 0
	usedMiB := 0
	totalMiB := 0
	users := map[string]bool{}
	statuses := map[string]int{}
	for _, node := range m.snapshot.Nodes {
		for _, gpu := range node.GPUs {
			gpuCount++
			usedMiB += gpu.MemoryUsedMiB
			totalMiB += gpu.MemoryTotalMiB
		}
	}
	for _, claim := range m.claims {
		if claim.User != "" {
			users[claim.User] = true
		}
		statuses[claim.Status]++
	}
	lines := []string{
		fmt.Sprintf("Nodes: %d", nodeCount),
		fmt.Sprintf("GPUs: %d", gpuCount),
		fmt.Sprintf("Users: %d", len(users)),
		fmt.Sprintf("Claims: %d", len(m.claims)),
		fmt.Sprintf("VRAM: %s / %s", formatGiB(usedMiB), formatGiB(totalMiB)),
	}
	if len(statuses) > 0 {
		lines = append(lines, statusSummary(statuses))
	}
	return cardStyle.Render(strings.Join(lines, "   "))
}

func (m model) nodeInventory() string {
	if m.scanning && len(m.snapshot.Nodes) == 0 {
		return subtleStyle.Render(m.scanLabel("Scanning nodes"))
	}
	if len(m.snapshot.Nodes) == 0 {
		return subtleStyle.Render("No nodes scanned yet.")
	}
	rows := make([]nodeInventoryRow, 0, len(m.snapshot.Nodes))
	claimCounts := map[string]int{}
	for _, claim := range m.claims {
		claimCounts[claim.Node]++
	}
	for _, node := range m.snapshot.Nodes {
		usedMiB := 0
		totalMiB := 0
		for _, gpu := range node.GPUs {
			usedMiB += gpu.MemoryUsedMiB
			totalMiB += gpu.MemoryTotalMiB
		}
		rows = append(rows, nodeInventoryRow{
			name:        node.Name,
			gpus:        len(node.GPUs),
			usedMiB:     usedMiB,
			totalMiB:    totalMiB,
			claims:      claimCounts[node.Name],
			warnings:    len(node.Warnings),
			status:      nodeInventoryStatus(node),
			statusStyle: nodeInventoryStatusStyle(node),
		})
	}
	sort.Slice(rows, func(i, j int) bool {
		return rows[i].name < rows[j].name
	})
	if m.terminalWidth() < 64 {
		return m.compactNodeInventory(rows)
	}
	return m.nodeInventoryTable(rows)
}

type nodeInventoryRow struct {
	name        string
	gpus        int
	usedMiB     int
	totalMiB    int
	claims      int
	warnings    int
	status      string
	statusStyle lipgloss.Style
}

func (m model) nodeInventoryTable(rows []nodeInventoryRow) string {
	widths := []int{10, 4, 13, 6, 4, 10}
	used := 0
	for _, width := range widths[:len(widths)-1] {
		used += width
	}
	separatorWidth := 2 * (len(widths) - 1)
	statusWidth := m.terminalWidth() - used - separatorWidth
	if statusWidth < 8 {
		statusWidth = 8
	}
	if statusWidth > 18 {
		statusWidth = 18
	}
	widths[len(widths)-1] = statusWidth
	table := [][]string{{"NODE", "GPUS", "VRAM", "CLAIMS", "WARN", "STATUS"}}
	for _, row := range rows {
		table = append(table, []string{
			row.name,
			fmt.Sprintf("%d", row.gpus),
			fmt.Sprintf("%s/%s", formatGiB(row.usedMiB), formatGiB(row.totalMiB)),
			fmt.Sprintf("%d", row.claims),
			fmt.Sprintf("%d", row.warnings),
			row.status,
		})
	}
	var b strings.Builder
	for rowIndex, row := range table {
		for colIndex, value := range row {
			value = fit(value, widths[colIndex])
			if rowIndex == 0 {
				value = headerStyle.Render(value)
			} else if colIndex == 5 {
				value = rows[rowIndex-1].statusStyle.Render(value)
			}
			b.WriteString(padRight(value, widths[colIndex]))
			if colIndex < len(row)-1 {
				b.WriteString("  ")
			}
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func (m model) compactNodeInventory(rows []nodeInventoryRow) string {
	width := m.terminalWidth()
	if width < 40 {
		width = 40
	}
	var b strings.Builder
	for i, row := range rows {
		line := fmt.Sprintf(
			"%s gpus=%d vram=%s/%s claims=%d warn=%d %s",
			row.name,
			row.gpus,
			formatGiB(row.usedMiB),
			formatGiB(row.totalMiB),
			row.claims,
			row.warnings,
			row.status,
		)
		b.WriteString(fit(line, width))
		if i < len(rows)-1 {
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func nodeInventoryStatus(node probe.NodeSnapshot) string {
	if len(node.Warnings) > 0 {
		return "warn"
	}
	if len(node.GPUs) == 0 {
		return "no gpu"
	}
	return "ok"
}

func nodeInventoryStatusStyle(node probe.NodeSnapshot) lipgloss.Style {
	style := lipgloss.NewStyle().Bold(true)
	switch nodeInventoryStatus(node) {
	case "ok":
		return style.Foreground(lipgloss.Color("42"))
	case "warn":
		return style.Foreground(lipgloss.Color("214"))
	default:
		return style.Foreground(lipgloss.Color("245"))
	}
}

func (m model) claimTable() string {
	if m.scanning && len(m.claims) == 0 && m.snapshot.Timestamp.IsZero() {
		return subtleStyle.Render(m.scanLabel("Scanning nodes"))
	}
	if len(m.claims) == 0 {
		return subtleStyle.Render("No GPU processes found.")
	}
	if m.terminalWidth() < 104 {
		return m.compactClaims()
	}
	widths := m.tableWidths()
	rows := [][]string{{"NODE", "GPU", "TYPE", "USED/TOTAL", "USER", "PID", "VRAM", "STATUS", "COMMAND/SESSION"}}
	for _, claim := range m.claims {
		session := claim.ProcessCommand
		if claim.SessionType != "" {
			session = claim.ProcessCommand + "/" + claim.SessionType
			if claim.SessionName != "" {
				session += ":" + claim.SessionName
			}
		}
		rows = append(rows, []string{
			claim.Node,
			fmt.Sprintf("%d", claim.GPUIndex),
			firstNonEmpty(claim.GPUProcessType, "-"),
			fmt.Sprintf("%s/%s", formatGiB(claim.UsedVRAMMiB), formatGiB(claim.GPUTotalMiB)),
			claim.User,
			fmt.Sprintf("%d", claim.PID),
			formatGiB(claim.UsedVRAMMiB),
			claim.Status,
			session,
		})
	}
	var b strings.Builder
	for rowIndex, row := range rows {
		for colIndex, value := range row {
			value = fit(value, widths[colIndex])
			if rowIndex == 0 {
				value = headerStyle.Render(value)
			} else if colIndex == 7 {
				value = statusStyle(row[colIndex]).Render(value)
			}
			b.WriteString(padRight(value, widths[colIndex]))
			if colIndex < len(row)-1 {
				b.WriteString("  ")
			}
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func (m model) compactClaims() string {
	width := m.terminalWidth()
	if width < 40 {
		width = 40
	}
	var b strings.Builder
	for i, claim := range m.claims {
		session := claim.ProcessCommand
		if claim.SessionType != "" {
			session = claim.ProcessCommand + "/" + claim.SessionType
			if claim.SessionName != "" {
				session += ":" + claim.SessionName
			}
		}
		firstPrefix := fmt.Sprintf(
			"%s gpu=%d type=%s user=%s pid=%d vram=%s/%s ",
			claim.Node,
			claim.GPUIndex,
			firstNonEmpty(claim.GPUProcessType, "-"),
			claim.User,
			claim.PID,
			formatGiB(claim.UsedVRAMMiB),
			formatGiB(claim.GPUTotalMiB),
		)
		second := "  " + session
		first := firstPrefix + claim.Status
		if len([]rune(first)) <= width {
			b.WriteString(firstPrefix)
			b.WriteString(statusStyle(claim.Status).Render(claim.Status))
		} else {
			b.WriteString(fit(first, width))
		}
		b.WriteByte('\n')
		b.WriteString(fit(second, width))
		if i < len(m.claims)-1 {
			b.WriteString("\n\n")
		}
	}
	return b.String()
}

func (m model) tableWidths() []int {
	widths := []int{9, 3, 4, 11, 10, 7, 7, 22, 16}
	used := 0
	for _, width := range widths[:len(widths)-1] {
		used += width
	}
	separatorWidth := 2 * (len(widths) - 1)
	commandWidth := m.terminalWidth() - used - separatorWidth
	if commandWidth < 16 {
		commandWidth = 16
	}
	if commandWidth > 42 {
		commandWidth = 42
	}
	widths[len(widths)-1] = commandWidth
	return widths
}

func (m model) terminalWidth() int {
	if m.width > 0 {
		return m.width
	}
	return 100
}

func (m model) warningList() string {
	warnings := m.snapshot.Warnings
	if len(warnings) == 0 {
		return ""
	}
	var b strings.Builder
	limit := 6
	if len(warnings) < limit {
		limit = len(warnings)
	}
	for i := 0; i < limit; i++ {
		warning := warnings[i]
		label := strings.TrimSpace(warning.Node + " " + warning.Probe)
		if label == "" {
			label = "probe"
		}
		fmt.Fprintf(&b, "%s %s\n", subtleStyle.Render(label+":"), warning.Message)
	}
	if len(warnings) > limit {
		fmt.Fprintf(&b, "%s\n", subtleStyle.Render(fmt.Sprintf("and %d more warnings", len(warnings)-limit)))
	}
	return strings.TrimRight(b.String(), "\n")
}

func (m model) footer() string {
	parts := []string{}
	if !m.snapshot.Timestamp.IsZero() {
		parts = append(parts, "last scan "+m.snapshot.Timestamp.Format("15:04:05"))
	}
	if m.duration > 0 {
		parts = append(parts, "scan took "+m.duration.Round(100*time.Millisecond).String())
	}
	parts = append(parts, "refresh "+m.interval.String())
	if m.scanning {
		if m.showScanStatus {
			parts = append(parts, m.scanLabel("scanning"))
		}
	}
	return strings.Join(parts, "   ")
}

func (m model) scanLabel(text string) string {
	frame := spinnerFrames[0]
	if len(spinnerFrames) > 0 {
		frame = spinnerFrames[m.spinnerIndex%len(spinnerFrames)]
	}
	if m.scanStarted.IsZero() {
		return spinnerStyle.Render(frame) + " " + text
	}
	elapsed := time.Since(m.scanStarted).Round(100 * time.Millisecond)
	if elapsed < 0 {
		elapsed = 0
	}
	return spinnerStyle.Render(frame) + " " + text + " " + elapsed.String()
}

func statusStyle(status string) lipgloss.Style {
	style := lipgloss.NewStyle().Bold(true)
	switch status {
	case attrib.StatusActive:
		return style.Foreground(lipgloss.Color("42"))
	case attrib.StatusIdle:
		return style.Foreground(lipgloss.Color("45"))
	case attrib.StatusProbablyStale, attrib.StatusOrphanCandidate, attrib.StatusProbablyUsingGPUUnknowingly:
		return style.Foreground(lipgloss.Color("203"))
	case attrib.StatusUnknown:
		return style.Foreground(lipgloss.Color("214"))
	default:
		return style.Foreground(lipgloss.Color("245"))
	}
}

func statusSummary(statuses map[string]int) string {
	keys := make([]string, 0, len(statuses))
	for key := range statuses {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	values := make([]string, 0, len(keys))
	for _, key := range keys {
		values = append(values, fmt.Sprintf("%s=%d", key, statuses[key]))
	}
	return strings.Join(values, " ")
}

func fit(value string, width int) string {
	runes := []rune(value)
	if width <= 0 || len(runes) <= width {
		return value
	}
	if width <= 1 {
		return string(runes[:width])
	}
	return string(runes[:width-1]) + "…"
}

func padRight(value string, width int) string {
	if width <= 0 {
		return value
	}
	plainWidth := len([]rune(stripANSI(value)))
	if plainWidth >= width {
		return value
	}
	return value + strings.Repeat(" ", width-plainWidth)
}

func stripANSI(value string) string {
	var b strings.Builder
	inEscape := false
	for _, r := range value {
		if inEscape {
			if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') {
				inEscape = false
			}
			continue
		}
		if r == '\x1b' {
			inEscape = true
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func formatGiB(mib int) string {
	if mib <= 0 {
		return "0.0G"
	}
	return fmt.Sprintf("%.1fG", float64(mib)/1024.0)
}
