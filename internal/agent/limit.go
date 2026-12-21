package agent

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

// LimitError is a CLI that reached the limit of its plan: it says when it
// comes back, when the CLI said so. Vicent never switches to another model
// by itself: it tells the person, who chooses.
type LimitError struct {
	Choice Choice
	// Resets is when it comes back (zero when unknown).
	Resets time.Time
	// Said is what the CLI said.
	Said string
}

func (e *LimitError) Error() string {
	name := Names[e.Choice.CLI]
	if e.Resets.IsZero() {
		return name + " reached the limit of its plan for now."
	}
	return name + " reached the limit of its plan. It comes back at " + e.Resets.UTC().Format("15:04") + " UTC."
}

// limitWords are what the CLIs say when a plan's limit is reached:
// Claude Code ("usage_limit_reached", or with an API key only "Request
// rejected (429)"), Codex ("You've hit your usage limit"), Gemini CLI
// ("exhausted your daily quota"), Antigravity (a 429 in its log).
var limitWords = []string{"usage_limit_reached", "usage limit", "rate_limit_error", "request rejected (429)", "hit your usage limit", "exhausted your", "quota exceeded", "resource_exhausted", "resource exhausted", "rate limit reached", "too many requests", " 429 ", "status 429", "code\":429", "code: 429"}

// isLimit says whether what a CLI said means its plan's limit.
func isLimit(said string) bool {
	m := strings.ToLower(said)
	for _, w := range limitWords {
		if strings.Contains(m, w) {
			return true
		}
	}
	return false
}

var (
	atClock = regexp.MustCompile(`(?i)(?:try again|resets?|available again|come back)[^0-9]{0,20}(?:at )?(\d{1,2})(?::(\d{2}))?\s*([ap]\.?m\.?)?`)
	inDur   = regexp.MustCompile(`(?i)(?:reset(?:s)? after|try again in|retry in|wait|in)\s+((?:\d+\s*(?:h|hours?|m|min(?:utes?)?|s|sec(?:onds?)?)\s*)+)`)
	durPart = regexp.MustCompile(`(?i)(\d+)\s*(h|m|s)`)
	unixAt  = regexp.MustCompile(`(?i)(?:resets?_?at"?\s*[:=]\s*"?|limit reached\|)(\d{10})`)
)

// resetFrom finds in what a CLI said when its limit comes back: a clock
// time ("try again at 7:20 PM", in UTC, as Codex writes it), a wait
// ("reset after 3h20m"), or a Unix time ("resetsAt": 1766512800).
func resetFrom(said string, now time.Time) time.Time {
	now = now.UTC()
	if m := unixAt.FindStringSubmatch(said); m != nil {
		if n, err := strconv.ParseInt(m[1], 10, 64); err == nil && n > now.Unix() {
			return time.Unix(n, 0).UTC()
		}
	}
	if m := inDur.FindStringSubmatch(said); m != nil {
		var d time.Duration
		for _, p := range durPart.FindAllStringSubmatch(m[1], -1) {
			n, _ := strconv.Atoi(p[1])
			switch strings.ToLower(p[2]) {
			case "h":
				d += time.Duration(n) * time.Hour
			case "m":
				d += time.Duration(n) * time.Minute
			case "s":
				d += time.Duration(n) * time.Second
			}
		}
		if d > 0 {
			return now.Add(d).Round(time.Minute)
		}
	}
	if m := atClock.FindStringSubmatch(said); m != nil {
		h, _ := strconv.Atoi(m[1])
		mi, _ := strconv.Atoi(m[2])
		ap := strings.ToLower(strings.ReplaceAll(m[3], ".", ""))
		if ap == "pm" && h < 12 {
			h += 12
		}
		if ap == "am" && h == 12 {
			h = 0
		}
		if h < 24 && mi < 60 {
			t := time.Date(now.Year(), now.Month(), now.Day(), h, mi, 0, 0, time.UTC)
			if !t.After(now) {
				t = t.Add(24 * time.Hour)
			}
			return t
		}
	}
	return time.Time{}
}
