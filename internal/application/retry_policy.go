package application

import (
	"strings"
	"time"
)

// Provider retry policy (S403): only transient failures are retried, with
// exponential backoff plus jitter and a hard cap, on the same account.
// Provider-advised Retry-After delays are honored. When retries are
// exhausted, M8-B failover may move the run to another bound account
// before any text was emitted (ADR-010 supersedes the old
// no-account-rotation stance; ADR-007 no-evasion still stands).

const (
	// maxProviderExecutions bounds provider executions per claimed run
	// when failures classify as transient.
	maxProviderExecutions = 3
	retryBaseBackoff      = 1 * time.Second
	retryMaxBackoff       = 30 * time.Second
)

type providerErrorClass int

const (
	errorPermanent providerErrorClass = iota
	errorTransient
)

var permanentErrorMarkers = []string{
	"unauthorized", "forbidden", "invalid", "policy_denied", "denied",
	"quota_exhausted", "400", "401", "403", "404",
}

var transientErrorMarkers = []string{
	"timeout", "timed_out", "temporar", "unavailable", "unreachable", "rate_limit",
	"ratelimit", "too_many_requests", "overloaded", "429", "500", "502", "503", "504",
}

// classifyProviderError decides whether a provider failure may be retried.
// The policy fails closed: anything not clearly transient is permanent.
// Permanent markers win over transient ones when both appear.
func classifyProviderError(code string, err error) providerErrorClass {
	text := strings.ToLower(code)
	if err != nil {
		text += " " + strings.ToLower(err.Error())
	}
	// M8-C: proxy failure is transient for this account (retry, then
	// failover) even when the proxy answered 403/407.
	if strings.Contains(text, "proxy_unavailable") {
		return errorTransient
	}
	for _, m := range permanentErrorMarkers {
		if strings.Contains(text, m) {
			return errorPermanent
		}
	}
	for _, m := range transientErrorMarkers {
		if strings.Contains(text, m) {
			return errorTransient
		}
	}
	return errorPermanent
}

// retryBackoff returns the delay before the next execution. attempt is the
// just-failed execution number (1-based). A provider Retry-After longer
// than the computed backoff wins; the base delay is capped, then jitter of
// up to 25% of the capped delay is added. jitter01 must be within [0,1].
func retryBackoff(attempt int, retryAfter *time.Duration, jitter01 float64) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	d := retryBaseBackoff << (attempt - 1)
	if retryAfter != nil && *retryAfter > d {
		d = *retryAfter
	}
	if d > retryMaxBackoff {
		d = retryMaxBackoff
	}
	if jitter01 < 0 {
		jitter01 = 0
	}
	if jitter01 > 1 {
		jitter01 = 1
	}
	return d + time.Duration(jitter01*0.25*float64(d))
}

func retryAfterDuration(seconds *int) *time.Duration {
	if seconds == nil || *seconds <= 0 {
		return nil
	}
	d := time.Duration(*seconds) * time.Second
	return &d
}
