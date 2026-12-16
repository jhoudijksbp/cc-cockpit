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

func TestFetchSaysShortlyWhyTheFeedIsDown(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	base := srv.URL
	srv.Close() // nothing listens there any more
	_, err := Fetch(base, time.Second)
	if want := "feed not reachable at " + base + ": connection refused"; err == nil || err.Error() != want {
		t.Fatalf("err = %v, want %q", err, want)
	}

	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	defer slow.Close()
	_, err = Fetch(slow.URL, 50*time.Millisecond)
	if want := "feed not reachable at " + slow.URL + ": no answer within 50ms"; err == nil || err.Error() != want {
		t.Fatalf("err = %v, want %q", err, want)
	}
}
