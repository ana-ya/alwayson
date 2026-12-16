package ui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/triageagent-dev/alwayson/internal/ax"
	"github.com/triageagent-dev/alwayson/internal/chat"
)

func TestAXConfirmationOrigin(t *testing.T) {
	h := Handler(Options{AXConfirm: &ax.Confirmations{}})
	for _, origin := range []string{"", "https://evil.example"} {
		r := httptest.NewRequest(http.MethodPost, "http://localhost/api/ax/confirm", strings.NewReader(`{"id":"x"}`))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusForbidden {
			t.Fatal(w.Code)
		}
	}
}

func TestVoiceUsesSeparateEngine(t *testing.T) {
	base := &chat.Engine{}
	interactive := &chat.Engine{Tools: &chat.AXTools{Confirm: &ax.Confirmations{Client: ax.New(nil, nil)}}}
	o := Options{Chat: interactive, VoiceChat: base}
	if len(interactive.ToolDecls()) != 4 || len(o.voiceChat().ToolDecls()) != 0 {
		t.Fatal("AX tools leaked into voice")
	}
	if (Options{Chat: base}).voiceChat() != base {
		t.Fatal("default voice engine changed")
	}
}
