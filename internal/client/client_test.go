package client

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestFetchShowsTheFeedsReason(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "cannot read the sessions directory: open /h/sessions: permission denied", http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	_, err := Fetch(srv.URL, time.Second)
	if err == nil || !strings.Contains(err.Error(), "503") || !strings.Contains(err.Error(), "permission denied") {
		t.Fatalf("err = %v, want the status and the feed's reason", err)
	}
}
