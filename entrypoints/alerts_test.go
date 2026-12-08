package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	glog "github.com/Laisky/go-utils/v7/log"
	"github.com/Laisky/zap"
	"github.com/Laisky/zap/zapcore"
	"github.com/spf13/viper"
)

func TestPateoFormatterKeepsExistingWireFields(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 5, 0, 123, time.UTC)
	form := pateoFormatter{fields: glog.NewDefaultPusherFormatter()}
	encoded, err := form.Format(zapcore.Entry{
		Level: zapcore.ErrorLevel, Time: now, LoggerName: "go-httpguard-test", Message: "fixture alert",
	}, []zapcore.Field{zap.String("fixture", "value")})
	if err != nil {
		t.Fatal(err)
	}

	var payload map[string]string
	if err := json.Unmarshal(encoded, &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload) != 3 || payload["title"] != "go-httpguard-test:fixture alert" ||
		payload["time"] != now.Format(time.RFC3339Nano) ||
		!strings.Contains(payload["content"], "message: fixture alert") ||
		!strings.Contains(payload["content"], `"fixture":"value"`) {
		t.Fatalf("unexpected alert payload: %v", payload)
	}
}

func TestConfiguredAlertProviders(t *testing.T) {
	type outbound struct {
		path, authorization string
		payload             map[string]any
	}
	observed := make(chan outbound, 4)
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			http.Error(w, "invalid fixture request", http.StatusBadRequest)
			return
		}
		observed <- outbound{r.URL.Path, r.Header.Get("Authorization"), payload}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":{"sendAlert":true}}`)
	}))
	defer remote.Close()
	ctx, stop := context.WithCancel(t.Context())
	defer stop()

	settings := viper.New()
	settings.Set("log-alert", true)
	settings.Set("host", "fixture")
	settings.Set("logger.push_api", remote.URL+"/graphql")
	settings.Set("logger.alert_type", "telegram")
	settings.Set("logger.push_token", "fixture-graphql-token")
	settings.Set("pateo_alert.push_api", remote.URL+"/pateo")
	settings.Set("pateo_alert.token", "fixture-pateo-token")

	logger, err := setupLogger(ctx, settings, glog.Shared)
	if err != nil {
		t.Fatal(err)
	}
	logger.Info("not an alert")
	logger.Error("fixture alert")

	want := map[string]bool{"/graphql": true, "/pateo": true}
	timeout := time.After(3 * time.Second)
	for len(want) > 0 {
		select {
		case got := <-observed:
			if !want[got.path] {
				t.Fatalf("unexpected or duplicate provider request to %q", got.path)
			}
			delete(want, got.path)
			if got.path == "/graphql" {
				vars, ok := got.payload["variables"].(map[string]any)
				if !ok || vars["type"] != "telegram" || vars["token"] != "fixture-graphql-token" {
					t.Fatal("GraphQL alert variables changed")
				}
				if message, ok := vars["msg"].(string); !ok || !strings.Contains(message, "fixture alert") {
					t.Fatal("GraphQL alert did not carry the error message")
				}
			} else if got.authorization != "Bearer fixture-pateo-token" ||
				got.payload["title"] != "go-utils.go-httpguard-fixture:fixture alert" || got.payload["time"] == "" {
				t.Fatal("Pateo alert header or envelope changed")
			}
		case <-timeout:
			t.Fatalf("alert delivery timed out for %v", want)
		}
	}
}
