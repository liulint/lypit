package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"os"
)

// Runs only at startup, after the complete data backup, inside the schema transaction.
// Historical tasks, receipts, media and credentials are deliberately left intact.
func migrateRealServices(tx *sql.Tx) error {
	var body []byte
	if err := tx.QueryRow("SELECT body FROM settings WHERE id=1").Scan(&body); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	}
	var cfg Settings
	if err := json.Unmarshal(body, &cfg); err != nil {
		return err
	}
	cfg = upgradeCurrentRegistry(withVendorRegistry(cfg))
	out := []Vendor{}
	for _, v := range cfg.Vendors {
		// Remove only recognizable, unconfigured seeds. User-created or configured
		// connections, including environment-backed connections, always survive.
		cap := ""
		for _, c := range capabilities {
			if v.ID == "legacy-"+c {
				cap = c
			}
		}
		base, env := "https://api.openai.com/v1", map[string]string{"text": "TEXT_API_KEY", "image": "IMAGE_API_KEY", "voice": "VOICE_API_KEY", "video": "ARK_API_KEY"}[cap]
		if cap == "video" {
			base = "https://ark.cn-beijing.volces.com/api/v3"
		}
		seedName := v.Name == "兼容 API 连接" || v.Name == "火山方舟（豆包）"
		unused := true
		for _, c := range capabilities {
			ep := endpointFor(cfg, c)
			if ep.VendorID == v.ID && ep.Model != "" && !(c == "voice" && ep.Model == "tts-1") {
				unused = false
			}
		}
		if cap != "" && env != "" && seedName && unused && v.Type == "api" && v.Base == base && v.KeyEnv == env && v.KeyMode != "local" && v.CredentialID == "" && os.Getenv(env) == "" {
			for _, c := range capabilities {
				if endpointFor(cfg, c).VendorID == v.ID {
					setEndpoint(&cfg, c, Endpoint{})
				}
			}
			continue
		}
		out = append(out, v)
	}
	cfg.Vendors = out
	cfg.Mode = "remote"
	cfg.Version++ // Invalidate unconfirmed quotes; confirmed tasks retain their snapshots.
	_, err := tx.Exec("UPDATE settings SET body=? WHERE id=1", jsonBytes(cfg))
	return err
}
