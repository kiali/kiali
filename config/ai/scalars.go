package ai

import (
	"fmt"
	"time"
)

// Credential represents a credential value that may be a literal string or a file path.
// It is defined in this package so AI config can use it without importing the parent
// config package. Package config re-exports it for the rest of Kiali.
// To resolve the actual credential content, use conf.GetCredential(field).
// File paths (starting with '/') are read with caching and automatic rotation support.
type Credential string

// String returns the credential value as a string.
func (c Credential) String() string {
	return string(c)
}

// DurationString is a duration expressed as a string (e.g. "5m", "1h") for config and API responses.
// Use ToDuration() to convert to time.Duration where needed.
// It lives here for the same import-cycle reason as Credential. Package config re-exports it.
type DurationString string

// ToDuration parses the duration string to time.Duration. Returns an error if the string is empty or invalid.
func (d DurationString) ToDuration() (time.Duration, error) {
	s := string(d)
	if s == "" {
		return 0, fmt.Errorf("duration string is empty")
	}
	return time.ParseDuration(s)
}
