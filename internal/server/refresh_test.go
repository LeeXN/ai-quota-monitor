package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"ai-quota-monitor/internal/config"
	"ai-quota-monitor/internal/model"
	"ai-quota-monitor/internal/provider"
)

func TestStatusReturnsBeforeSlowProviderAndShowsPartialResults(t *testing.T) {
	release := make(chan struct{})
	started := make(chan struct{}, 1)
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" {
			started <- struct{}{}
			<-release
		}
		fmt.Fprint(w, `{"remaining":75}`)
	}))
	defer remote.Close()
	defer close(release)

	cfg := &config.Config{TimeoutSec: 5, Providers: []config.ProviderConfig{
		{ID: "slow", Name: "Slow", Type: "http_json", Auth: config.AuthConfig{Mode: "none"}, HTTP: &config.HTTPProviderConfig{URL: remote.URL + "/slow", Windows: []config.WindowMapping{{RemainingPctPath: "remaining"}}}},
		{ID: "fast", Name: "Fast", Type: "http_json", Auth: config.AuthConfig{Mode: "none"}, HTTP: &config.HTTPProviderConfig{URL: remote.URL + "/fast", Windows: []config.WindowMapping{{RemainingPctPath: "remaining"}}}},
	}}
	config.ApplyDefaults(cfg)
	handler := New(cfg, "", false, provider.NewEngine(cfg, false)).Handler()
	read := func() model.DashboardResponse {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("GET", "/api/status", nil))
		var out model.DashboardResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	response := make(chan model.DashboardResponse, 1)
	go func() { response <- read() }()
	select {
	case initial := <-response:
		if len(initial.Snapshots) != 2 || !initial.Refreshing {
			t.Fatalf("expected immediate pending sources, got %+v", initial)
		}
	case <-time.After(time.Second):
		t.Fatal("status waited for the slow provider")
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("slow provider did not start")
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		snapshot := read()
		if snapshot.Refreshing && snapshot.Snapshots[0].Status == model.StatusLoading &&
			snapshot.Snapshots[1].Status == model.StatusOK {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("fast provider result did not appear during slow request: %+v", snapshot)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
