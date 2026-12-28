package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDraftVendorModelsUsesCurrentKeyAndNeverSavesOrInfers(t *testing.T) {
	s := testStudio(t)
	before, _ := s.store.settings()
	calls := 0
	remote := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method != "GET" || r.URL.Path != "/v1/models" || r.Header.Get("Authorization") != "Bearer draft-model-secret" {
			t.Error("wrong metadata request", r.Method, r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"provider/full-model","name":"draft-model-secret","capabilities":["text"]}]}`))
	}))
	defer remote.Close()
	old := http.DefaultTransport
	http.DefaultTransport = remote.Client().Transport
	defer func() { http.DefaultTransport = old }()
	v := Vendor{ID: "new", Name: "新厂商", Type: "api", Protocol: "openai", KeyMode: "local", Base: remote.URL + "/v1"}
	b := request(t, s, "POST", "/api/vendors/models", map[string]any{"vendor": v, "api_key": "draft-model-secret"}, 200)
	var cat ModelCatalog
	if json.Unmarshal(b, &cat) != nil || len(cat.Models) != 1 || cat.Models[0].ID != "provider/full-model" || strings.Contains(string(b), "draft-model-secret") || calls != 1 {
		t.Fatal(string(b), calls)
	}
	after, _ := s.store.settings()
	if string(jsonBytes(before)) != string(jsonBytes(after)) {
		t.Fatal("discovery changed settings")
	}
	if _, err := os.Stat(filepath.Join(s.data, "credentials")); !os.IsNotExist(err) {
		t.Fatal("discovery persisted a key", err)
	}
}

func TestDraftVendorModelsResolvesOnlySavedCredentialReferences(t *testing.T) {
	s := testStudio(t)
	cfg := saveLocalKey(t, s, localKeySettings(), "existing-key-secret", 200)
	v := cfg.Vendors[0]
	v.CredentialID = "ffffffffffffffffffffffff"
	_, ep, secret, err := s.resolveVendorDraft(v, "")
	if err != nil || secret != "existing-key-secret" || ep.CredentialID != cfg.Vendors[0].CredentialID {
		t.Fatal("saved key not retained", err)
	}
	v.ID = "unsaved"
	v.CredentialID = cfg.Vendors[0].CredentialID
	if _, _, _, err = s.resolveVendorDraft(v, ""); err == nil {
		t.Fatal("forged credential reference accepted")
	}
	request(t, s, "POST", "/api/vendors/models", map[string]any{"vendor": v}, 400)
}
