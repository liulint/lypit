//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"runtime"
)

func platformExecutableDirs(home string) []string {
	dirs := []string{
		filepath.Join(home, ".volta", "bin"), filepath.Join(home, ".asdf", "shims"),
		filepath.Join(home, ".npm-global", "bin"), filepath.Join(home, ".nvm", "current", "bin"),
		filepath.Join(home, ".local", "share", "fnm", "aliases", "default", "bin"),
		filepath.Join(home, "Library", "Application Support", "fnm", "aliases", "default", "bin"),
	}
	nvm := os.Getenv("NVM_DIR")
	if !filepath.IsAbs(nvm) {
		nvm = filepath.Join(home, ".nvm")
	}
	return append(dirs, nodeVersionBins(filepath.Join(nvm, "versions", "node"))...)
}

func platformCLIPaths(name string) []string {
	if runtime.GOOS != "darwin" || name != "codex" {
		return nil
	}
	home, _ := os.UserHomeDir()
	paths := []string{}
	for _, root := range []string{"/Applications", filepath.Join(home, "Applications")} {
		paths = append(paths,
			filepath.Join(root, "Codex.app", "Contents", "Resources", "codex"),
			filepath.Join(root, "ChatGPT.app", "Contents", "Resources", "codex-cli", "CodexCLI.app", "Contents", "MacOS", "codex"))
	}
	return paths
}
