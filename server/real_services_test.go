package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRealServiceMigrationFailureKeepsOriginalData(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	st, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = st.db.Exec("UPDATE settings SET body='invalid-json' WHERE id=1"); err != nil {
		t.Fatal(err)
	}
	if _, err = st.db.Exec("PRAGMA user_version=1"); err != nil {
		t.Fatal(err)
	}
	st.close()
	if reopened, err := openStore(dir); err == nil {
		reopened.close()
		t.Fatal("invalid settings accepted")
	}
	db, err := sql.Open("sqlite", filepath.Join(dir, "studio.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var body string
	var version int
	if err = db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 1 {
		t.Fatal(version, err)
	}
	if err = db.QueryRow("SELECT body FROM settings WHERE id=1").Scan(&body); err != nil || body != "invalid-json" {
		t.Fatal(body, err)
	}
}

func TestHelloCLIDraftUsesNativeAdapters(t *testing.T) {
	for _, adapter := range []string{"codex", "claude"} {
		t.Run(adapter, func(t *testing.T) {
			tmp := t.TempDir()
			for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
				t.Setenv(name, tmp)
			}
			scenario := "text"
			if adapter == "claude" {
				scenario = "claude"
			}
			ep := Endpoint{CLI: adapter, Executable: fakeCLI(t, scenario)}
			if reply, err := helloCLI(context.Background(), ep); err != nil || reply != `{"ok":true}` {
				t.Fatal(reply, err)
			}
		})
	}
}

func TestFreshSettingsRequireRealServices(t *testing.T) {
	st, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.close()
	cfg, err := st.settings()
	if err != nil || cfg.Mode != "remote" || len(cfg.Vendors) != 0 || cfg.RegistryVersion != 1 {
		t.Fatal(cfg, err)
	}
	if _, err = resolveEndpoint(cfg, "text"); err == nil {
		t.Fatal("unconfigured text silently accepted")
	}
	s := testStudio(t)
	s.allowMock = false
	cfg.Mode = "mock"
	request(t, s, "PUT", "/api/settings", cfg, 400)
}

func TestRealServiceMigrationBacksUpAndRetainsSnapshots(t *testing.T) {
	for _, key := range []string{"TEXT_API_KEY", "IMAGE_API_KEY", "VOICE_API_KEY", "ARK_API_KEY"} {
		t.Setenv(key, "")
	}
	dir := filepath.Join(t.TempDir(), "data")
	st, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg := upgradeCurrentRegistry(withVendorRegistry(mockSettings()))
	// Preserve an actually configured compatible service and its binding.
	cfg.Image.Model = "gpt-image-1"
	if _, err = st.db.Exec("UPDATE settings SET body=? WHERE id=1", jsonBytes(cfg)); err != nil {
		t.Fatal(err)
	}
	p, err := st.create("旧作品", "故事", "电影", "16:9", 60)
	if err != nil {
		t.Fatal(err)
	}
	job := Task{ID: uid(), ProjectID: p.ID, Mode: "mock", Status: "completed", Config: cfg}
	original := jsonBytes(cfg)
	if _, err = st.db.Exec("INSERT INTO tasks VALUES(?,?,?,?,?,?)", job.ID, p.ID, job.Status, jsonBytes(job), jsonBytes(p), original); err != nil {
		t.Fatal(err)
	}
	if _, err = st.db.Exec("PRAGMA user_version=1"); err != nil {
		t.Fatal(err)
	}
	st.close()
	st, err = openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err = st.settings()
	if err != nil || cfg.Mode != "remote" || cfg.Version != 2 || len(cfg.Vendors) != 1 || cfg.Image.VendorID != "legacy-image" || cfg.Text.VendorID != "" || cfg.Video.VendorID != "" || cfg.Voice.VendorID != "" {
		t.Fatal(cfg, err)
	}
	var snapshot []byte
	if err = st.db.QueryRow("SELECT config FROM tasks WHERE id=?", job.ID).Scan(&snapshot); err != nil || string(snapshot) != string(original) {
		t.Fatal("snapshot changed", err)
	}
	var version int
	if err = st.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 2 {
		t.Fatal(version, err)
	}
	st.close()
	st, err = openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.close()
	cfg, _ = st.settings()
	if cfg.Version != 2 {
		t.Fatal("migration reran")
	}
	backups, err := os.ReadDir(dir + " Backups")
	if err != nil || len(backups) != 1 {
		t.Fatal(backups, err)
	}
	manifest, err := os.ReadFile(filepath.Join(dir+" Backups", backups[0].Name(), "backup-manifest.json"))
	var info dataBackupManifest
	if err != nil || json.Unmarshal(manifest, &info) != nil || info.Schema != 1 || info.Files["studio.db"] == "" {
		t.Fatal("missing original backup", err)
	}
}

func TestVendorHelloUsesDraftKeyWithoutSavingAndNeverRetries(t *testing.T) {
	s := testStudio(t)
	before, _ := s.store.settings()
	calls := 0
	status := 200
	provider := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method != "POST" || r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer draft-secret" {
			t.Error("wrong hello request")
		}
		body, _ := io.ReadAll(r.Body)
		var input struct {
			Model    string `json:"model"`
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
			MaxTokens int `json:"max_tokens"`
		}
		if json.Unmarshal(body, &input) != nil || input.Model != "gpt-test" || len(input.Messages) != 1 || input.Messages[0].Content != "hello" || input.MaxTokens != 0 {
			t.Error(string(body))
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"hello draft-secret"}}]}`))
	}))
	defer provider.Close()
	// This test suite has no parallel tests; restore the default transport before cleanup.
	oldTransport := http.DefaultTransport
	http.DefaultTransport = provider.Client().Transport
	defer func() { http.DefaultTransport = oldTransport }()
	input := map[string]any{"vendor": Vendor{ID: "draft", Name: "测试", Kind: "openai", Type: "api", Protocol: "openai", Base: provider.URL + "/v1", KeyMode: "local"}, "api_key": "draft-secret", "model": "gpt-test"}
	b := request(t, s, "POST", "/api/vendors/test", input, 200)
	if calls != 1 || strings.Contains(string(b), "draft-secret") || !strings.Contains(string(b), "[REDACTED]") {
		t.Fatal(calls, string(b))
	}
	after, _ := s.store.settings()
	if string(jsonBytes(before)) != string(jsonBytes(after)) {
		t.Fatal("hello saved settings")
	}
	if _, err := os.Stat(filepath.Join(s.data, "credentials")); !os.IsNotExist(err) {
		t.Fatal("hello persisted credentials", err)
	}
	status = 401
	request(t, s, "POST", "/api/vendors/test", input, 400)
	if calls != 2 {
		t.Fatal("hello retried", calls)
	}
	// A browser-supplied credential ID cannot select another encrypted key.
	id, err := s.encryptCredential("other", "private-secret")
	if err != nil {
		t.Fatal(err)
	}
	input["vendor"] = Vendor{ID: "draft", Name: "测试", Kind: "openai", Type: "api", Protocol: "openai", Base: provider.URL + "/v1", KeyMode: "local", CredentialID: id}
	input["api_key"] = ""
	request(t, s, "POST", "/api/vendors/test", input, 400)
	if calls != 2 {
		t.Fatal("untrusted credential accepted")
	}
}

func TestHelloRejectsRedirectAndNonTextModels(t *testing.T) {
	redirected := false
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/target" {
			redirected = true
		}
		w.Header().Set("Location", "/target")
		w.WriteHeader(307)
	}))
	defer server.Close()
	if _, err := helloAPI(context.Background(), Endpoint{Base: server.URL, Model: "gpt-test"}, "secret", server.Client().Transport); err == nil || redirected {
		t.Fatal("redirect followed", err)
	}
	s := testStudio(t)
	request(t, s, "POST", "/api/vendors/test", map[string]any{"vendor": Vendor{ID: "v", Name: "音乐", Kind: "minimax", Type: "api", Protocol: "minimax", Base: "https://example.com/v1", KeyMode: "local"}, "model": "music-3.0", "api_key": "secret"}, 400)
}
