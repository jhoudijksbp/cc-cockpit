// Package client asks the feed for the current snapshot.
package client

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"cc-cockpit/internal/session"
)

// Fetch gets GET <base>/sessions within timeout.
func Fetch(base string, timeout time.Duration) (session.Snapshot, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/sessions", nil)
	if err != nil {
		return session.Snapshot{}, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return session.Snapshot{}, fmt.Errorf("feed not reachable at %s: %w", base, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		// The feed says why in the body, e.g. which directory it cannot read.
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		if msg := strings.TrimSpace(string(body)); msg != "" {
			return session.Snapshot{}, fmt.Errorf("feed answered %s: %s", resp.Status, msg)
		}
		return session.Snapshot{}, fmt.Errorf("feed answered %s", resp.Status)
	}
	var snap session.Snapshot
	if err := json.NewDecoder(resp.Body).Decode(&snap); err != nil {
		return session.Snapshot{}, fmt.Errorf("feed sent something unreadable: %w", err)
	}
	return snap, nil
}
