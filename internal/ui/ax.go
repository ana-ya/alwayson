package ui

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/triageagent-dev/alwayson/internal/chat"
)

func (o Options) voiceChat() *chat.Engine {
	if o.VoiceChat != nil {
		return o.VoiceChat
	}
	return o.Chat
}

func (o Options) confirmAX(w http.ResponseWriter, r *http.Request) {
	// Require a browser-originated request with a non-simple content type.
	origin, err := url.Parse(r.Header.Get("Origin"))
	if err != nil || origin.Host == "" || !strings.EqualFold(origin.Host, r.Host) ||
		(origin.Scheme != "http" && origin.Scheme != "https") ||
		!strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "same-origin confirmation required"})
		return
	}
	var req struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&req); err != nil || req.ID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid confirmation"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute+15*time.Second)
	defer cancel()
	v, verified, err := o.AXConfirm.Confirm(ctx, req.ID)
	out := map[string]any{"verified": verified, "task": v}
	if err != nil {
		out["error"] = err.Error()
	}
	writeJSON(w, http.StatusOK, out)
}
