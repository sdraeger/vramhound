package privacy

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"strings"
)

func CommandShown(command string, logFull bool) string {
	command = strings.TrimSpace(command)
	if command == "" {
		return "unknown"
	}
	if logFull {
		return truncate(command, 140)
	}
	fields := strings.Fields(command)
	if len(fields) == 0 {
		return "unknown"
	}
	base := filepath.Base(fields[0])
	return truncate(base, 80)
}

func ProcessClass(command string) string {
	command = strings.ToLower(strings.TrimSpace(command))
	if command == "" {
		return "unknown"
	}
	first := command
	if fields := strings.Fields(command); len(fields) > 0 {
		first = filepath.Base(fields[0])
	}
	switch {
	case strings.Contains(command, "ipykernel") || strings.Contains(command, "jupyter"):
		return "jupyter"
	case strings.Contains(first, "python") || strings.Contains(first, "torchrun") || strings.Contains(first, "accelerate"):
		return "python"
	case strings.Contains(first, "rscript") || first == "r":
		return "r"
	case strings.Contains(first, "matlab"):
		return "matlab"
	case strings.Contains(first, "docker") || strings.Contains(first, "containerd"):
		return "container"
	case strings.Contains(first, "bash") || strings.Contains(first, "zsh") || strings.Contains(first, "sh"):
		return "shell"
	default:
		return first
	}
}

func ReportUser(user string, anonymize bool) string {
	if !anonymize || user == "" {
		return user
	}
	sum := sha256.Sum256([]byte(user))
	return "user_" + hex.EncodeToString(sum[:])[:10]
}

func truncate(value string, max int) string {
	if len(value) <= max {
		return value
	}
	if max <= 1 {
		return value[:max]
	}
	return value[:max-1] + "…"
}
