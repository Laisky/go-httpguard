package httpguard

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/spf13/viper"
	"github.com/valyala/fasthttp"
)

func TestControllerHTTPContract(t *testing.T) {
	audits := make(chan map[string]any, 8)
	backend := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/audit" {
			var record map[string]any
			if err := json.NewDecoder(req.Body).Decode(&record); err != nil {
				http.Error(w, "invalid audit fixture", http.StatusBadRequest)
				return
			}
			audits <- record
			_, _ = io.WriteString(w, "{}")
			return
		}
		w.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(w, req.Method+" "+req.URL.RequestURI())
	}))
	t.Cleanup(backend.Close)

	oldSettings, oldClient := Settings, httpClient
	t.Cleanup(func() { Settings, httpClient = oldSettings, oldClient })
	Settings = viper.New()
	Settings.SetConfigType("yaml")
	if err := Settings.ReadConfig(strings.NewReader(`
users:
  - username: reader
    password: fixture-password
    permissions:
      GET: ["/allowed"]
      HEAD: ["/allowed"]
  - username: reader
    password: ignored-duplicate
    permissions:
      get: ["/other"]
`)); err != nil {
		t.Fatal(err)
	}
	Settings.Set("backend", backend.URL)
	Settings.Set("audit", backend.URL+"/audit")
	httpClient = backend.Client()

	const key = "standalone-test-fixture"
	controller := NewController(NewAuth(key), NewAudit(), NewBackend())
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := &fasthttp.Server{Handler: fasthttp.CompressHandler(getRequestHandler(controller))}
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	t.Cleanup(func() {
		_ = server.Shutdown()
		<-done
	})

	expires := time.Now().Add(time.Minute).Truncate(time.Second).UTC()
	sign := func(claims jwt.MapClaims) string {
		t.Helper()
		signed, err := jwt.NewWithClaims(jwt.SigningMethodHS512, claims).SignedString([]byte(key))
		if err != nil {
			t.Fatal(err)
		}
		return signed
	}
	client := &http.Client{Timeout: 3 * time.Second}
	for _, tc := range []struct {
		name, method, path string
		cookie             string
		basic              bool
		wantCode           int
		wantBody           string
		wantAudit          bool
	}{
		{"cookie and query", http.MethodGet, "/allowed?a=1", sign(jwt.MapClaims{"uid": "reader", "exp": expires.Unix()}), false, 202, "GET /allowed?a=1", true},
		{"signed legacy claims", http.MethodGet, "/allowed", sign(jwt.MapClaims{"username": "reader", "expires_at": expires.Format(time.RFC3339)}), false, 202, "GET /allowed", true},
		{"basic auth", http.MethodGet, "/allowed/child", "", true, 202, "GET /allowed/child", true},
		{"HEAD", http.MethodHead, "/allowed", "", true, 202, "", true},
		{"no credentials", http.MethodGet, "/allowed", "", false, 403, "", false},
		{"method denied", http.MethodPost, "/allowed", "", true, 403, "", false},
		{"path denied", http.MethodGet, "/other", "", true, 403, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req, err := http.NewRequestWithContext(t.Context(), tc.method, "http://"+listener.Addr().String()+tc.path, nil)
			if err != nil {
				t.Fatal(err)
			}
			if tc.basic {
				req.SetBasicAuth("reader", "fixture-password")
			}
			if tc.cookie != "" {
				req.AddCookie(&http.Cookie{Name: "token", Value: tc.cookie})
			}
			resp, err := client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			body, err := io.ReadAll(resp.Body)
			if err != nil {
				t.Fatal(err)
			}
			if resp.StatusCode != tc.wantCode || !bytes.Equal(body, []byte(tc.wantBody)) {
				t.Fatalf("response = %d %q; want %d %q", resp.StatusCode, body, tc.wantCode, tc.wantBody)
			}
			if tc.wantAudit {
				select {
				case got := <-audits:
					path, _, _ := strings.Cut(tc.path, "?")
					if got["username"] != "reader" || got["method"] != tc.method || got["path"] != path {
						t.Fatalf("unexpected audit record: %v", got)
					}
					if tc.cookie != "" && got["expires_at"] != expires.Format(time.RFC3339Nano) {
						t.Fatalf("unexpected audit expiration: %v", got["expires_at"])
					}
				case <-time.After(3 * time.Second):
					t.Fatal("no audit record")
				}
			}
		})
	}
	client.CloseIdleConnections()
}
