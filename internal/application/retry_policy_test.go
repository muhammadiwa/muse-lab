package application

import (
	"errors"
	"testing"
	"time"
)

func TestClassifyProviderError(t *testing.T) {
	cases := []struct {
		code string
		err  error
		want providerErrorClass
	}{
		{"rate_limited", nil, errorTransient},
		{"service_unavailable", nil, errorTransient},
		{"request_timeout", nil, errorTransient},
		{"provider_503", nil, errorTransient},
		{"", errors.New("connection timeout"), errorTransient},
		{"unauthorized", nil, errorPermanent},
		{"invalid_api_key", nil, errorPermanent},
		{"quota_exhausted", nil, errorPermanent},
		{"policy_denied", nil, errorPermanent},
		{"", errors.New("401 unauthorized"), errorPermanent},
		{"mystery_failure", nil, errorPermanent},
		{"", nil, errorPermanent},
		// Permanent markers win when both classes appear.
		{"timeout_after_unauthorized", nil, errorPermanent},
	}
	for _, c := range cases {
		if got := classifyProviderError(c.code, c.err); got != c.want {
			t.Errorf("classify(%q, %v) = %v, want %v", c.code, c.err, got, c.want)
		}
	}
}

func TestRetryBackoff(t *testing.T) {
	if got := retryBackoff(1, nil, 0); got != 1*time.Second {
		t.Errorf("attempt1 = %v, want 1s", got)
	}
	if got := retryBackoff(2, nil, 0); got != 2*time.Second {
		t.Errorf("attempt2 = %v, want 2s", got)
	}
	if got := retryBackoff(3, nil, 0); got != 4*time.Second {
		t.Errorf("attempt3 = %v, want 4s", got)
	}
	// Cap applies to large attempts.
	if got := retryBackoff(10, nil, 0); got != retryMaxBackoff {
		t.Errorf("attempt10 = %v, want cap %v", got, retryMaxBackoff)
	}
	// Retry-After longer than the computed backoff wins.
	ra := 5 * time.Second
	if got := retryBackoff(1, &ra, 0); got != 5*time.Second {
		t.Errorf("retryAfter = %v, want 5s", got)
	}
	// Jitter adds at most 25% of the capped delay.
	if got := retryBackoff(2, nil, 1); got != 2500*time.Millisecond {
		t.Errorf("jitter max = %v, want 2.5s", got)
	}
	if got := retryBackoff(2, nil, 0.5); got != 2250*time.Millisecond {
		t.Errorf("jitter half = %v, want 2.25s", got)
	}
	// Out-of-range jitter clamps.
	if got := retryBackoff(1, nil, 7); got != 1250*time.Millisecond {
		t.Errorf("jitter clamp hi = %v, want 1.25s", got)
	}
	if got := retryBackoff(1, nil, -3); got != 1*time.Second {
		t.Errorf("jitter clamp lo = %v, want 1s", got)
	}
	// Attempt below 1 behaves as attempt 1.
	if got := retryBackoff(0, nil, 0); got != 1*time.Second {
		t.Errorf("attempt0 = %v, want 1s", got)
	}
}

func TestRetryAfterDuration(t *testing.T) {
	if retryAfterDuration(nil) != nil {
		t.Errorf("nil seconds = non-nil, want nil")
	}
	zero := 0
	if retryAfterDuration(&zero) != nil {
		t.Errorf("zero seconds = non-nil, want nil")
	}
	three := 3
	got := retryAfterDuration(&three)
	if got == nil || *got != 3*time.Second {
		t.Errorf("3s = %v, want 3s", got)
	}
}
