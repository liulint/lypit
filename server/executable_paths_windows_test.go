package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWindowsCLIDiscoveryWithoutRefreshedPATH(t *testing.T) {
	root := t.TempDir()
	npm := filepath.Join(root, "用户 空格", "npm")
	nvm := filepath.Join(root, "Node 空格")
	t.Setenv("APPDATA", filepath.Dir(npm))
	t.Setenv("NVM_SYMLINK", nvm)
	t.Setenv("PATH", root)
	t.Setenv("PATHEXT", ".EXE;.CMD")
	entry := filepath.Join(npm, "node_modules", "@openai", "codex", "bin", "codex.js")
	for _, dir := range []string{filepath.Dir(entry), nvm} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{entry, filepath.Join(npm, "codex.cmd"), filepath.Join(nvm, "node.exe")} {
		if err := os.WriteFile(path, []byte("fixture; never executed"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	path, err := cliExecutable(Endpoint{CLI: "codex"})
	if err != nil || path != filepath.Join(npm, "codex.cmd") {
		t.Fatal("npm CLI not found", path, err)
	}
	node, err := findLocalExecutable("node")
	if err != nil || node != filepath.Join(nvm, "node.exe") {
		t.Fatal("nvm Node not found", node, err)
	}
}
