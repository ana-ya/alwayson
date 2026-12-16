package browsersession

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCookieSecurity(t *testing.T) {
	m := New()
	var got string
	h := m.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = FromContext(r.Context()) }))
	for _, tc := range []struct {
		url    string
		secure bool
	}{
		{"http://localhost:8090/", false},
		{"http://127.0.0.1:8090/", false},
		{"https://example.com/", true},
		{"http://example.com/", true},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", tc.url, nil))
		cookies := w.Result().Cookies()
		if len(cookies) != 1 || cookies[0].Secure != tc.secure || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode {
			t.Fatal(tc, cookies)
		}
		original := got
		r := httptest.NewRequest("POST", tc.url+"api/chat", nil)
		r.AddCookie(cookies[0])
		h.ServeHTTP(httptest.NewRecorder(), r)
		if got == "" || got != original {
			t.Fatal("session not retained")
		}
		cookies[0].Value += "x"
		r = httptest.NewRequest("POST", tc.url+"api/chat", nil)
		r.AddCookie(cookies[0])
		h.ServeHTTP(httptest.NewRecorder(), r)
		if got != "" {
			t.Fatal("tampered cookie accepted")
		}
	}
}
func TestSameOrigin(t *testing.T) {
	for _, tc := range []struct {
		target, origin string
		ok             bool
	}{
		{"http://localhost:8090/api/ax/confirm", "http://localhost:8090", true},
		{"http://localhost:8090/api/ax/confirm", "http://evil.example", false},
		{"http://localhost:8090/api/ax/confirm", "", false},
		{"https://example.com/api/ax/confirm", "http://example.com", false},
		{"https://example.com/api/ax/confirm", "https://example.com", true},
	} {
		r := httptest.NewRequest("POST", tc.target, nil)
		r.Header.Set("Origin", tc.origin)
		if SameOrigin(r) != tc.ok {
			t.Fatal(tc)
		}
	}
}
