package main

import (
	"os"
	"path/filepath"
)

func platformExecutableDirs(home string) []string {
	return absoluteDirs([]string{os.Getenv("NVM_SYMLINK"), filepath.Join(home, ".volta", "bin")})
}

func platformCLIPaths(string) []string { return nil }
