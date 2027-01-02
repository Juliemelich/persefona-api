package server

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Juliemelich/persefona-api/internal/config"
	"github.com/Juliemelich/persefona-api/internal/health"
)

func TestRequestLogHasNothingAboutTheVisitor(t *testing.T) {
	var out bytes.Buffer
	handler := requestLogger(slog.New(slog.NewTextHandler(&out, nil)))(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTeapot)
		_, _ = w.Write([]byte("body"))
	}))

	r := httptest.NewRequest(http.MethodGet, "/files/documents/1/a.pdf?token=secret-query", nil)
	r.RemoteAddr = "203.0.113.7:4711"
	r.Header.Set("X-Real-Ip", "198.51.100.9")
	r.Header.Set("X-Forwarded-For", "198.51.100.10")
	r.Header.Set("User-Agent", "secret-agent")
	r.Header.Set("Referer", "https://secret-referrer.example")
	r.Header.Set("Cookie", "secret=cookie")
	handler.ServeHTTP(httptest.NewRecorder(), r)

	line := out.String()
	for _, want := range []string{"method=GET", "path=/files/documents/1/a.pdf", "status=418", "bytes=4"} {
		if !strings.Contains(line, want) {
			t.Errorf("missing %q in %q", want, line)
		}
	}
	for _, private := range []string{"203.0.113.7", "4711", "198.51.100", "secret"} {
		if strings.Contains(line, private) {
			t.Errorf("the log must not contain %q: %q", private, line)
		}
	}
}

func TestNoIndexOnlyInStaging(t *testing.T) {
	for _, staging := range []bool{true, false} {
		cfg := &config.Config{
			JwtSecret:          strings.Repeat("j", 32),
			HmacSecretKey:      strings.Repeat("h", 32),
			CorsAllowedOrigins: []string{allowedOrigin},
			Staging:            staging,
		}
		h := newHarnessFromConfig(t, cfg, nil, health.NewReadiness(time.Second))
		want := ""
		if staging {
			want = "noindex, nofollow"
		}
		// Also answers that never reach a handler: 404, 401 and 403.
		for path, method := range map[string]string{
			"/health": http.MethodGet, "/missing": http.MethodGet, "/images/x": http.MethodGet,
			"/v1/admin/articles": http.MethodGet, "/v1/auth/staff/login": http.MethodPost,
		} {
			if got := h.do(method, path, "").Header.Get("X-Robots-Tag"); got != want {
				t.Errorf("staging=%v %s: got %q, want %q", staging, path, got, want)
			}
		}
	}
}
