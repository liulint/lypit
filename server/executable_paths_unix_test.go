//go:build !windows

package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCLIDiscoveryOutsideShellPATH(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("NVM_DIR", filepath.Join(home, "自定义 nvm"))
	t.Setenv("PATH", "/usr/bin:/bin")
	root := filepath.Join(os.Getenv("NVM_DIR"), "versions", "node")
	for _, version := range []string{"v9.9.9", "v24.16.0", "v24.9.0"} {
		bin := filepath.Join(root, version, "bin")
		if err := os.MkdirAll(bin, 0700); err != nil {
			t.Fatal(err)
		}
		// Merely discovering this file must never execute it.
		if err := os.WriteFile(filepath.Join(bin, "codex"), []byte("#!/usr/bin/env node\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	want := filepath.Join(root, "v24.16.0", "bin", "codex")
	got, err := cliExecutable(Endpoint{CLI: "codex"})
	if err != nil || got != want {
		t.Fatal("CLI not discovered in newest nvm installation", got, err)
	}
	// Simulate an npm launcher needing node, without invoking a real model.
	node := filepath.Join(filepath.Dir(want), "node")
	if err := os.WriteFile(node, []byte("#!/bin/sh\nprintf 'local-node-ok'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	cmd, err := newCLICommand(context.Background(), got, "codex")
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.Output()
	if err != nil || string(out) != "local-node-ok" {
		t.Fatal("npm launcher could not find node", string(out), err)
	}
	if _, err := cliExecutable(Endpoint{CLI: "codex", Executable: filepath.Join(home, "missing")}); err == nil {
		t.Fatal("explicit invalid path silently replaced")
	}
	// PATH remains the first choice and the server environment is unchanged.
	t.Setenv("PATH", filepath.Join(root, "v9.9.9", "bin"))
	got, err = cliExecutable(Endpoint{CLI: "codex"})
	if err != nil || !strings.Contains(got, "v9.9.9") {
		t.Fatal("PATH preference changed", got, err)
	}
}
