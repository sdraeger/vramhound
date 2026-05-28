package transport

import (
	"reflect"
	"testing"

	"vramhound/internal/config"
)

func TestBuildSSHArgs(t *testing.T) {
	node := config.Node{Host: "a40-01.example.edu", User: "simon", Port: 2222, JumpHost: "login.example.edu"}
	got := BuildSSHArgs(node, []string{"echo", "hello world"})
	want := []string{
		"-T",
		"-o", "BatchMode=yes",
		"-o", "ConnectTimeout=8",
		"-o", "ServerAliveInterval=5",
		"-o", "ServerAliveCountMax=1",
		"-p", "2222",
		"-J", "login.example.edu",
		"simon@a40-01.example.edu",
		"--",
		"echo 'hello world'",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("args = %#v, want %#v", got, want)
	}
}
