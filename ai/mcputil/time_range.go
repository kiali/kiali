package mcputil

import (
	"errors"
	"time"

	"github.com/prometheus/common/model"
)

// ParseSinceTo reads the optional `since` and `to` tool arguments. `to` is an RFC3339 timestamp.
// `since` is an RFC3339 timestamp or a duration such as "30m", "2h" or "1d" before `to`, or
// before defaultEnd when `to` is not set. Arguments that are not set are returned as nil.
func ParseSinceTo(args map[string]interface{}, defaultEnd time.Time) (*time.Time, *time.Time, error) {
	var to *time.Time
	if raw := GetStringArg(args, "to"); raw != "" {
		parsed := GetTimeArg(args, "to")
		if parsed.IsZero() {
			return nil, nil, errors.New("bad request, query parameter 'to' must be an RFC3339 timestamp such as '2026-01-02T15:04:05Z'")
		}
		to = &parsed
	}

	end := defaultEnd
	if to != nil {
		end = *to
	}

	var since *time.Time
	if raw := GetStringArg(args, "since"); raw != "" {
		if parsed := GetTimeArg(args, "since"); !parsed.IsZero() {
			since = &parsed
		} else if d, err := model.ParseDuration(raw); err == nil && d > 0 {
			start := end.Add(-time.Duration(d))
			since = &start
		} else {
			return nil, nil, errors.New("bad request, query parameter 'since' must be an RFC3339 timestamp or a duration such as '30m', '2h' or '1d'")
		}
		if !since.Before(end) {
			return nil, nil, errors.New("bad request, 'since' must be before 'to'")
		}
	}
	return since, to, nil
}
