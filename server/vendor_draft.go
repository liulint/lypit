package main

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// Resolve a form without persisting it. Browser-supplied credential references
// are never trusted; an existing encrypted key is looked up by saved vendor ID.
func (s *Studio) resolveVendorDraft(v Vendor, apiKey string) (Vendor, Endpoint, string, error) {
	cfg := Settings{RegistryVersion: 1, Vendors: []Vendor{v}}
	if err := validateRegistry(&cfg); err != nil {
		return v, Endpoint{}, "", err
	}
	v = cfg.Vendors[0]
	if len(apiKey) > 8192 || strings.ContainsAny(apiKey, "\r\n\x00") || strings.TrimSpace(apiKey) != apiKey {
		return v, Endpoint{}, "", errors.New("API Key 格式无效")
	}
	ep := Endpoint{Transport: v.Type, CLI: v.CLI, Executable: v.Executable, Base: v.Base, KeyEnv: v.KeyEnv, KeyMode: v.KeyMode, VendorID: v.ID}
	if v.Type == "cli" {
		return v, ep, "", nil
	}
	if v.KeyMode == "local" && apiKey != "" {
		return v, ep, apiKey, nil
	}
	saved, err := s.store.settings()
	if err != nil {
		return v, ep, "", err
	}
	for _, old := range saved.Vendors {
		if old.ID == v.ID {
			ep.CredentialID = old.CredentialID
		}
	}
	secret, err := s.credential(ep)
	return v, ep, secret, err
}

// Model discovery is metadata only. It uses the current form and never saves
// credentials, changes bindings, starts a CLI, or performs inference.
func (s *Studio) draftVendorModels(c *gin.Context) {
	var input struct {
		Vendor Vendor `json:"vendor"`
		APIKey string `json:"api_key"`
	}
	if !bind(c, &input) {
		return
	}
	v, _, secret, err := s.resolveVendorDraft(input.Vendor, input.APIKey)
	if err != nil {
		result(c, nil, err)
		return
	}
	if v.Type == "cli" {
		c.JSON(200, localCLIModels(v))
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
	defer cancel()
	stop := context.AfterFunc(s.ctx, cancel)
	defer stop()
	cat, err := fetchModelCatalog(ctx, v, secret, http.DefaultTransport)
	result(c, cat, err)
}
