package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestMacOSLauncherReplacement(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("macOS shell launcher")
	}
	for _, scenario := range []string{"no-previous", "graceful-exit", "exit-timeout", "lookup-failure"} {
		t.Run(scenario, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "发行包 with spaces")
			if err := os.Mkdir(dir, 0755); err != nil {
				t.Fatal(err)
			}
			write := func(name, content string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0755); err != nil {
					t.Fatal(err)
				}
			}
			write("start.command", macOSLauncher)
			write("lypit-studio", "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$LAUNCH_ARGS\"\n")
			// Restrict discovery to our test child; never discover the user's app.
			lookup := "#!/bin/sh\nexit 1\n"
			if scenario == "lookup-failure" {
				lookup = "#!/bin/sh\nexit 2\n"
			}
			if scenario == "graceful-exit" || scenario == "exit-timeout" {
				body := "printf ready; exec sleep 120"
				if scenario == "exit-timeout" {
					body = "trap '' TERM; " + body
					write("sleep", "#!/bin/sh\nexit 0\n")
				}
				old := exec.Command("sh", "-c", body)
				ready, err := old.StdoutPipe()
				if err != nil {
					t.Fatal(err)
				}
				if err := old.Start(); err != nil {
					t.Fatal(err)
				}
				done := make(chan error, 1)
				t.Cleanup(func() {
					_ = old.Process.Kill()
					select {
					case <-done:
					case <-time.After(5 * time.Second):
						t.Error("test child did not exit")
					}
				})
				go func() { done <- old.Wait() }()
				if _, err := io.ReadFull(ready, make([]byte, 5)); err != nil {
					t.Fatal(err)
				}
				lookup = fmt.Sprintf("#!/bin/sh\nprintf '%%s\\n' %d\n", old.Process.Pid)
			}
			write("pgrep", lookup)
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, "sh", filepath.Join(dir, "start.command"), "-data", "中文 path", "-listen=127.0.0.1:8099")
			argsPath := filepath.Join(dir, "args.txt")
			cmd.Env = append(os.Environ(), "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"), "LAUNCH_ARGS="+argsPath)
			output, err := cmd.CombinedOutput()
			wantSuccess := scenario == "no-previous" || scenario == "graceful-exit"
			if (err == nil) != wantSuccess || ctx.Err() != nil {
				t.Fatalf("err=%v context=%v output=%s", err, ctx.Err(), output)
			}
			args, readErr := os.ReadFile(argsPath)
			if wantSuccess {
				want := strings.Join([]string{"-root", dir, "-user-data", "-open-browser", "-data", "中文 path", "-listen=127.0.0.1:8099", ""}, "\n")
				if readErr != nil || string(args) != want {
					t.Fatalf("launch args=%q err=%v", args, readErr)
				}
			} else if !os.IsNotExist(readErr) {
				t.Fatalf("new app must not start on failure: %v", readErr)
			}
		})
	}
}
