package transport

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"vramhound/internal/config"
)

type Result struct {
	Stdout   string        `json:"stdout"`
	Stderr   string        `json:"stderr"`
	ExitCode int           `json:"exit_code"`
	Duration time.Duration `json:"duration"`
}

type Transport interface {
	Run(ctx context.Context, node config.Node, command []string) (Result, error)
}

type Local struct{}

type SSH struct{}

func New(kind string) (Transport, error) {
	switch kind {
	case "local":
		return Local{}, nil
	case "ssh":
		return SSH{}, nil
	default:
		return nil, fmt.Errorf("unsupported transport %q", kind)
	}
}

func (Local) Run(ctx context.Context, node config.Node, command []string) (Result, error) {
	return runCommand(ctx, command)
}

func (SSH) Run(ctx context.Context, node config.Node, command []string) (Result, error) {
	return runCommand(ctx, append([]string{"ssh"}, BuildSSHArgs(node, command)...))
}

func runCommand(ctx context.Context, command []string) (Result, error) {
	if len(command) == 0 {
		return Result{ExitCode: -1}, errors.New("empty command")
	}
	start := time.Now()
	cmd := exec.CommandContext(ctx, command[0], command[1:]...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	result := Result{
		Stdout:   stdout.String(),
		Stderr:   stderr.String(),
		ExitCode: exitCode(err),
		Duration: time.Since(start),
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return result, fmt.Errorf("run %s: %w", command[0], ctxErr)
	}
	if err != nil {
		return result, fmt.Errorf("run %s: %w", command[0], err)
	}
	return result, nil
}

func exitCode(err error) int {
	if err == nil {
		return 0
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode()
	}
	return -1
}

func BuildSSHArgs(node config.Node, command []string) []string {
	args := []string{
		"-T",
		"-o", "BatchMode=yes",
		"-o", "ConnectTimeout=8",
		"-o", "ServerAliveInterval=5",
		"-o", "ServerAliveCountMax=1",
	}
	if node.Port > 0 {
		args = append(args, "-p", strconv.Itoa(node.Port))
	}
	if node.JumpHost != "" {
		args = append(args, "-J", node.JumpHost)
	}
	target := node.Host
	if node.User != "" {
		target = node.User + "@" + target
	}
	args = append(args, target, "--", ShellJoin(command))
	return args
}

func ShellJoin(command []string) string {
	quoted := make([]string, 0, len(command))
	for _, arg := range command {
		quoted = append(quoted, shellQuote(arg))
	}
	return strings.Join(quoted, " ")
}

func shellQuote(value string) string {
	if value == "" {
		return "''"
	}
	if strings.IndexFunc(value, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("_-./:=,+%", r))
	}) == -1 {
		return value
	}
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}
