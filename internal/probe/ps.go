package probe

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"vramhound/internal/privacy"
)

type ProcessRow struct {
	PID  int
	PPID int
	User string
	Comm string
	Args string
}

func PSCommandForPIDs(pids []int) []string {
	parts := make([]string, 0, len(pids))
	for _, pid := range uniqueSorted(pids) {
		parts = append(parts, strconv.Itoa(pid))
	}
	return []string{"ps", "-ww", "-o", "pid=", "-o", "ppid=", "-o", "user=", "-o", "stat=", "-o", "etimes=", "-o", "pcpu=", "-o", "rss=", "-o", "tty=", "-o", "comm=", "-o", "args=", "-p", strings.Join(parts, ",")}
}

func PSAllCommand() []string {
	return []string{"ps", "-ww", "-eo", "pid=", "-o", "ppid=", "-o", "user=", "-o", "comm=", "-o", "args="}
}

func ParsePSOutput(output string, logFullCommands bool) ([]Process, error) {
	var processes []Process
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 9 {
			return nil, fmt.Errorf("parse ps line %q: expected at least 9 fields", line)
		}
		pid, err := strconv.Atoi(fields[0])
		if err != nil {
			return nil, fmt.Errorf("parse pid in %q: %w", line, err)
		}
		ppid, err := strconv.Atoi(fields[1])
		if err != nil {
			return nil, fmt.Errorf("parse ppid in %q: %w", line, err)
		}
		age, err := strconv.ParseInt(fields[4], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("parse etimes in %q: %w", line, err)
		}
		cpu, err := strconv.ParseFloat(fields[5], 64)
		if err != nil {
			return nil, fmt.Errorf("parse pcpu in %q: %w", line, err)
		}
		rssKiB, err := strconv.Atoi(fields[6])
		if err != nil {
			return nil, fmt.Errorf("parse rss in %q: %w", line, err)
		}
		comm := fields[8]
		args := comm
		if len(fields) > 9 {
			args = strings.Join(fields[9:], " ")
		}
		command := comm
		if logFullCommands {
			command = args
		}
		processes = append(processes, Process{
			PID:          pid,
			PPID:         ppid,
			User:         fields[2],
			State:        fields[3],
			AgeSeconds:   age,
			CPUPercent:   cpu,
			RSSMiB:       (rssKiB + 1023) / 1024,
			TTY:          fields[7],
			Command:      command,
			CommandShown: privacy.CommandShown(args, logFullCommands),
		})
	}
	return processes, nil
}

func ParseProcessRows(output string) (map[int]ProcessRow, error) {
	rows := map[int]ProcessRow{}
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 4 {
			return nil, fmt.Errorf("parse process list line %q: expected at least 4 fields", line)
		}
		pid, err := strconv.Atoi(fields[0])
		if err != nil {
			return nil, fmt.Errorf("parse pid in %q: %w", line, err)
		}
		ppid, err := strconv.Atoi(fields[1])
		if err != nil {
			return nil, fmt.Errorf("parse ppid in %q: %w", line, err)
		}
		args := fields[3]
		if len(fields) > 4 {
			args = strings.Join(fields[4:], " ")
		}
		rows[pid] = ProcessRow{
			PID:  pid,
			PPID: ppid,
			User: fields[2],
			Comm: fields[3],
			Args: args,
		}
	}
	return rows, nil
}

func EnrichProcesses(processes []Process, rows map[int]ProcessRow, tmuxPanes []Session, jupyterKernels []string) ([]Process, []Session) {
	var sessions []Session
	seenSession := map[string]bool{}
	for i := range processes {
		ancestors := Ancestors(processes[i].PID, rows, 64)
		processes[i].AncestryPIDs = ancestors
		if parent, ok := rows[processes[i].PPID]; ok {
			processes[i].ParentCommand = parent.Comm
		}
		processes[i].OrphanCandidate = isOrphanCandidate(processes[i], rows)
		if session, ok := matchTmux(processes[i], ancestors, tmuxPanes); ok {
			processes[i].SessionType = session.Type
			processes[i].SessionName = session.Name
			session.RelatedPID = processes[i].PID
			addSession(&sessions, seenSession, session)
			continue
		}
		if session, ok := matchAncestrySession(processes[i], ancestors, rows); ok {
			processes[i].SessionType = session.Type
			processes[i].SessionName = session.Name
			session.RelatedPID = processes[i].PID
			addSession(&sessions, seenSession, session)
			continue
		}
		if session, ok := matchJupyter(processes[i], rows, jupyterKernels); ok {
			processes[i].SessionType = session.Type
			processes[i].SessionName = session.Name
			session.RelatedPID = processes[i].PID
			addSession(&sessions, seenSession, session)
		}
	}
	return processes, sessions
}

func Ancestors(pid int, rows map[int]ProcessRow, limit int) []int {
	ancestors := []int{}
	seen := map[int]bool{}
	current, ok := rows[pid]
	for ok && current.PPID > 0 && len(ancestors) < limit {
		if seen[current.PPID] {
			break
		}
		seen[current.PPID] = true
		ancestors = append(ancestors, current.PPID)
		current, ok = rows[current.PPID]
	}
	return ancestors
}

func isOrphanCandidate(process Process, rows map[int]ProcessRow) bool {
	if process.PPID <= 1 {
		return true
	}
	parent, ok := rows[process.PPID]
	if !ok {
		return true
	}
	parentComm := strings.ToLower(parent.Comm)
	return parentComm == "systemd" || parentComm == "init"
}

func matchTmux(process Process, ancestors []int, panes []Session) (Session, bool) {
	pids := map[int]bool{process.PID: true}
	for _, pid := range ancestors {
		pids[pid] = true
	}
	for _, pane := range panes {
		if pids[pane.PID] {
			return pane, true
		}
	}
	return Session{}, false
}

func matchAncestrySession(process Process, ancestors []int, rows map[int]ProcessRow) (Session, bool) {
	for _, pid := range ancestors {
		row, ok := rows[pid]
		if !ok {
			continue
		}
		comm := strings.ToLower(row.Comm)
		switch {
		case strings.Contains(comm, "sshd"):
			return Session{Type: "ssh", Name: "sshd", PID: pid, User: process.User, Command: row.Comm}, true
		case strings.Contains(comm, "tmux"):
			return Session{Type: "tmux", Name: "unknown", PID: pid, User: process.User, Command: row.Comm}, true
		case process.TTY != "?" && isShell(comm):
			return Session{Type: "shell", Name: process.TTY, PID: pid, User: process.User, Command: row.Comm}, true
		}
	}
	return Session{}, false
}

func matchJupyter(process Process, rows map[int]ProcessRow, kernels []string) (Session, bool) {
	row, ok := rows[process.PID]
	args := strings.ToLower(process.Command)
	if ok {
		args = strings.ToLower(row.Args)
	}
	for _, kernel := range kernels {
		if strings.Contains(args, strings.ToLower(kernel)) {
			return Session{Type: "jupyter", Name: kernel, PID: process.PID, User: process.User, KernelID: kernel}, true
		}
	}
	if strings.Contains(args, "ipykernel") || strings.Contains(args, "jupyter") {
		return Session{Type: "jupyter", Name: "kernel_unknown", PID: process.PID, User: process.User}, true
	}
	return Session{}, false
}

func isShell(command string) bool {
	switch command {
	case "bash", "zsh", "sh", "fish", "tcsh", "csh", "ksh":
		return true
	default:
		return false
	}
}

func addSession(sessions *[]Session, seen map[string]bool, session Session) {
	key := fmt.Sprintf("%s:%s:%d:%d", session.Type, session.Name, session.PID, session.RelatedPID)
	if seen[key] {
		return
	}
	seen[key] = true
	*sessions = append(*sessions, session)
}

func uniqueSorted(values []int) []int {
	set := map[int]bool{}
	for _, value := range values {
		if value > 0 {
			set[value] = true
		}
	}
	out := make([]int, 0, len(set))
	for value := range set {
		out = append(out, value)
	}
	sort.Ints(out)
	return out
}
