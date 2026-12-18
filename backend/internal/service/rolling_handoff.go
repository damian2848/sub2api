package service

import (
	"os"
	"strconv"
	"time"
)

// Temporary HTTP replicas run alongside a normal instance only during a
// release. They need the ordinary auth, scheduling, usage and billing paths,
// but must not run a second copy of singleton background jobs.
func rolloutBridge() bool { return os.Getenv("SUB2API_ROLLOUT_BRIDGE") == "1" }

func startPrimaryJob(start func()) {
	if !rolloutBridge() {
		start()
	}
}

// A normal cold start still removes stale Redis slots. During handoff the
// older process owns live slots and waiting counters, so rely on releases
// and their existing TTL instead. Do not leave cleanup off indefinitely.
func preserveRollingSlots(now time.Time) bool {
	if rolloutBridge() {
		return true
	}
	until, err := strconv.ParseInt(os.Getenv("SUB2API_PRESERVE_SLOTS_UNTIL"), 10, 64)
	return err == nil && until > now.Unix() && until <= now.Add(2*time.Hour).Unix()
}
