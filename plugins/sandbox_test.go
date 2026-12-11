package plugins

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFileSandboxBlocksTraversal(t *testing.T) {
	root := t.TempDir()
	sb := NewFileSandbox(root)
	rf := &ReadFile{FileSandbox: sb}

	_, err := rf.Execute(context.Background(), `{"path":"../outside.txt"}`)
	if err == nil || !strings.Contains(err.Error(), "访问被拒绝") {
		t.Fatalf("expected traversal rejection, got %v", err)
	}

	target := filepath.Join(root, "ok.txt")
	if err := os.WriteFile(target, []byte("hello"), 0644); err != nil {
		t.Fatal(err)
	}
	out, err := rf.Execute(context.Background(), `{"path":"ok.txt"}`)
	if err != nil || !strings.Contains(out, "hello") {
		t.Fatalf("expected ok.txt read, got out=%q err=%v", out, err)
	}
}

func TestRunCommandBlocksShellInterpreters(t *testing.T) {
	rc := NewRunCommand(t.TempDir())
	for _, cmd := range []string{"powershell", "cmd", "sh", "bash", "python", "rm"} {
		_, err := rc.Execute(context.Background(), `{"command":"`+cmd+`","args":"-c echo hi"}`)
		if err == nil {
			t.Fatalf("expected command %q to be blocked", cmd)
		}
	}
}
