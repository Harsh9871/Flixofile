package auth

import (
	"sync"
	"time"
)

const (
	defaultMaxFailures  = 5
	defaultFailureWin   = 1 * time.Minute
	defaultLockoutDur   = 1 * time.Minute
	maxTrackedClients   = 1024
)

type attemptState struct {
	failures    int
	windowStart time.Time
	lockedUntil time.Time
	lastSeen    time.Time
}

// rateLimiter tracks failed login attempts per client IP to slow down brute-force attacks.
type rateLimiter struct {
	mu          sync.Mutex
	clients     map[string]attemptState
	maxFailures int
	window      time.Duration
	lockout     time.Duration
	now         func() time.Time
}

func newRateLimiter(now func() time.Time) *rateLimiter {
	return &rateLimiter{
		clients:     make(map[string]attemptState),
		maxFailures: defaultMaxFailures,
		window:      defaultFailureWin,
		lockout:     defaultLockoutDur,
		now:         now,
	}
}

// allow reports whether clientIP may attempt login and, if blocked, how long to wait.
func (rl *rateLimiter) allow(clientIP string) (bool, time.Duration) {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := rl.now()
	state, ok := rl.clients[clientIP]
	if !ok {
		return true, 0
	}

	if now.Before(state.lockedUntil) {
		return false, state.lockedUntil.Sub(now)
	}

	if now.Sub(state.windowStart) >= rl.window {
		delete(rl.clients, clientIP)
	}
	return true, 0
}

// recordFailure increments the failed login count for clientIP and locks out if threshold is reached.
func (rl *rateLimiter) recordFailure(clientIP string) {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := rl.now()
	rl.evictIfFull(now)

	state, ok := rl.clients[clientIP]
	if !ok || now.Sub(state.windowStart) >= rl.window {
		state = attemptState{
			failures:    0,
			windowStart: now,
		}
	}

	state.failures++
	state.lastSeen = now
	if state.failures >= rl.maxFailures {
		state.lockedUntil = now.Add(rl.lockout)
	}
	rl.clients[clientIP] = state
}

// reset clears failure tracking for clientIP after a successful login.
func (rl *rateLimiter) reset(clientIP string) {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	delete(rl.clients, clientIP)
}

func (rl *rateLimiter) evictIfFull(now time.Time) {
	if len(rl.clients) < maxTrackedClients {
		return
	}
	for ip, st := range rl.clients {
		if now.After(st.lockedUntil) && now.Sub(st.windowStart) >= rl.window {
			delete(rl.clients, ip)
		}
	}
	// If still at capacity, remove oldest seen entries so memory stays bounded.
	if len(rl.clients) >= maxTrackedClients {
		for ip := range rl.clients {
			delete(rl.clients, ip)
			if len(rl.clients) < maxTrackedClients/2 {
				break
			}
		}
	}
}
