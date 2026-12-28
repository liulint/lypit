package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCLIHelloReportsModel404BeforeWebsocketFallbackAndRedactsSecrets(t *testing.T) {
	s := testStudio(t)
	t.Setenv("LYPIT_TEST_SECRET_TOKEN", "private-hello-fixture")
	marker := filepath.Join(t.TempDir(), "launches.jsonl")
	t.Setenv("LYPIT_TEST_CLI_MARKER", marker)
	v := Vendor{ID: "draft", Name: "Codex", Type: "cli", CLI: "codex", Executable: fakeCLI(t, "hello-model-404")}
	b := request(t, s, "POST", "/api/vendors/test", map[string]any{"vendor": v, "model": "remote-magpie/group/6.1sol"}, 400)
	var out struct {
		Error      string             `json:"error"`
		Diagnostic CLIHelloDiagnostic `json:"diagnostic"`
	}
	if json.Unmarshal(b, &out) != nil || out.Diagnostic.Category != "model_not_found" || !strings.Contains(out.Error, "模型不存在") || out.Diagnostic.ExitCode != 1 || out.Diagnostic.Model != "remote-magpie/group/6.1sol" || out.Diagnostic.Executable != v.Executable {
		t.Fatal(string(b))
	}
	if strings.Contains(string(b), "private-hello-fixture") || !strings.Contains(out.Diagnostic.Stderr, "[REDACTED]") || !strings.Contains(out.Diagnostic.Stdout, "knows no model") {
		t.Fatal("missing or unsafe diagnostics", string(b))
	}
	launches, err := os.ReadFile(marker)
	if err != nil || strings.Count(string(launches), "\n") != 1 || !strings.Contains(string(launches), `"--model","remote-magpie/group/6.1sol"`) {
		t.Fatal("retry or model mutation", string(launches), err)
	}
}

func TestCLIHelloTimeoutAndExitClassification(t *testing.T) {
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	for _, tc := range []struct{ output, category string }{
		{"401 Unauthorized", "authentication"}, {"403 forbidden", "permission"}, {"429 rate limit", "quota"},
	} {
		if got, _ := classifyCLIHello(context.Background(), tc.output); got != tc.category {
			t.Fatal(got)
		}
	}
	if got, _ := classifyCLIHello(ctx, "falling back to HTTP"); got != "timeout" {
		t.Fatal(got)
	}
	if got, _ := classifyCLIHello(context.Background(), "426 Upgrade Required"); got != "connection" {
		t.Fatal(got)
	}
}

func TestInspectVendorReadsOnlyMetadataAndDoesNotRunCLI(t *testing.T) {
	s := testStudio(t)
	home := t.TempDir()
	marker := filepath.Join(home, "launches.jsonl")
	t.Setenv("LYPIT_TEST_CLI_MARKER", marker)
	t.Setenv("CODEX_HOME", home)
	config := []byte("model = 'remote-magpie/group/codex'\n[model_providers.private]\napi_key = 'never-return-this'\n")
	if err := os.WriteFile(filepath.Join(home, "config.toml"), config, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "models_cache.json"), []byte(`{"models":[{"slug":"remote-magpie/group/6.1sol","visibility":"list"}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	v := Vendor{ID: "draft", Name: "Codex", Type: "cli", CLI: "codex", Executable: fakeCLI(t, "fail")}
	b := request(t, s, "POST", "/api/vendors/inspect", map[string]any{"vendor": v}, 200)
	if strings.Contains(string(b), "never-return-this") || !strings.Contains(string(b), v.Executable) || !strings.Contains(string(b), "remote-magpie/group/6.1sol") || !strings.Contains(string(b), "remote-magpie/group/codex") {
		t.Fatal(string(b))
	}
	// The native fixture writes a marker in cwd whenever it is executed.
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("unexpected CLI marker", err)
	}
	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte("model='base'\nprofile='work'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if model, note := codexConfiguredModel(); model != "" || !strings.Contains(note, "profile") {
		t.Fatal(model, note)
	}
}

func TestVendorSetupAdoptsOnlyExplicitTextBindingAndKeepsOtherServices(t *testing.T) {
	s := testStudio(t)
	cfg, _ := s.store.settings()
	before := cfg
	v := Vendor{ID: "setup-cli", Name: "Codex", Type: "cli", CLI: "codex"}
	cfg.Vendors = append(cfg.Vendors, v)
	payload := map[string]any{}
	_ = json.Unmarshal(jsonBytes(cfg), &payload)
	payload["section"] = "vendors"
	payload["setup_text"] = Endpoint{VendorID: v.ID, Model: "remote-magpie/group/6.1sol"}
	request(t, s, "PUT", "/api/settings", payload, 200)
	saved, _ := s.store.settings()
	if saved.Text.VendorID != v.ID || saved.Text.Model != "remote-magpie/group/6.1sol" || saved.Image.VendorID != before.Image.VendorID || saved.Image.Model != before.Image.Model || saved.Video.VendorID != before.Video.VendorID || saved.Video.Model != before.Video.Model {
		t.Fatal(saved)
	}
	payload["version"] = saved.Version
	payload["setup_text"] = Endpoint{VendorID: "missing", Model: "x"}
	request(t, s, "PUT", "/api/settings", payload, 400)
	unchanged, _ := s.store.settings()
	if unchanged.Version != saved.Version || unchanged.Text != saved.Text {
		t.Fatal("failed setup mutated settings")
	}
}

func TestCLIPackageVersionMetadata(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "bin"), 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "bin", "codex")
	if err := os.WriteFile(path, []byte("metadata only"), 0700); err != nil {
		t.Fatal(err)
	}
	packageFile := filepath.Join(root, "package.json")
	if err := os.WriteFile(packageFile, []byte(`{"name":"@openai/codex","version":"0.167.0"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if version := cliPackageVersion(path, "codex"); version != "0.167.0" {
		t.Fatal(version)
	}
	if version := cliPackageVersion(path, "claude"); version != "" {
		t.Fatal("unrelated package version accepted", version)
	}
}

func TestHelloAPIActionableStatusWithoutRetryOrRawErrorLeak(t *testing.T) {
	for _, tc := range []struct {
		status int
		hint   string
	}{{401, "认证失败"}, {403, "访问被拒绝"}, {404, "完整模型 ID"}, {429, "额度不足"}} {
		calls := 0
		remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls++
			w.WriteHeader(tc.status)
			_, _ = w.Write([]byte("private-provider-credential"))
		}))
		_, err := helloAPI(context.Background(), Endpoint{Base: remote.URL, Model: "provider/full-model"}, "private-provider-credential", remote.Client().Transport)
		remote.Close()
		if err == nil || !strings.Contains(err.Error(), tc.hint) || strings.Contains(err.Error(), "private-provider-credential") || calls != 1 {
			t.Fatal(tc.status, calls, err)
		}
	}
}
