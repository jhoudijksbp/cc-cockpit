package inbox

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"cc-cockpit/internal/session"
)

// PrefsFileName is the file in the state folder that keeps how the inbox shows
// its list, as the web page keeps it per browser.
const PrefsFileName = "inbox.json"

// DefaultIdleAfter is after how many hours a your-turn session counts as idle,
// as on the web page.
const DefaultIdleAfter = 4

// IdleChoices are the hours a takes the setting through, in order; 0 is never.
var IdleChoices = []float64{1, 4, 12, 24, 0}

// Prefs is how the inbox shows its list.
type Prefs struct {
	// IdleAfterHours: after how many hours a your-turn session counts as idle
	// (0: never); nil is DefaultIdleAfter.
	IdleAfterHours *float64 `json:"idleAfterHours,omitempty"`
	// IdleOpen: the collapsed "Idle" section is open.
	IdleOpen bool `json:"idleOpen,omitempty"`
}

// IdleAfter is the setting in hours, the default when unset.
func (p Prefs) IdleAfter() float64 {
	if p.IdleAfterHours == nil || *p.IdleAfterHours < 0 {
		return DefaultIdleAfter
	}
	return *p.IdleAfterHours
}

// nextIdleAfter is the choice after h; one that is not a choice goes to the first.
func nextIdleAfter(h float64) float64 {
	for i, c := range IdleChoices {
		if c == h {
			return IdleChoices[(i+1)%len(IdleChoices)]
		}
	}
	return IdleChoices[0]
}

// IdleLabel renders the setting: "4h", or "never" for 0.
func IdleLabel(h float64) string {
	if h <= 0 {
		return "never"
	}
	return Age(time.Duration(h * float64(time.Hour)))
}

// isOld: a your-turn session that went idle at least hours ago. One of unknown
// age is not old, and with 0 hours none is.
func isOld(s session.Session, hours float64, now time.Time) bool {
	if s.Status != session.Idle || hours <= 0 || s.Since.IsZero() {
		return false
	}
	return now.Sub(s.Since) >= time.Duration(hours*float64(time.Hour))
}

// LoadPrefs reads the file; a missing or broken one gives the defaults.
func LoadPrefs(path string) Prefs {
	var p Prefs
	b, err := os.ReadFile(path)
	if err != nil {
		return Prefs{}
	}
	if json.Unmarshal(b, &p) != nil {
		return Prefs{}
	}
	return p
}

// SavePrefs writes the file atomically, creating its folder.
func SavePrefs(path string, p Prefs) error {
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".inbox-*.json")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(append(b, '\n'))
	cerr := tmp.Close()
	if err := errors.Join(werr, cerr); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return nil
}
