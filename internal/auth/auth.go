// Package auth manages ephemeral rotating credentials, hashed verification, sessions, and rate limiting.
package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"math/big"
	"sync"
	"time"
)

var (
	// ErrInvalidCredentials indicates the submitted username or password did not match.
	ErrInvalidCredentials = errors.New("invalid username or password")
)

// RateLimitError indicates a client IP has been temporarily blocked after repeated failures.
type RateLimitError struct {
	RetryAfter time.Duration
}

func (e *RateLimitError) Error() string {
	return fmt.Sprintf("too many failed login attempts; retry in %s", e.RetryAfter.Round(time.Second))
}

// Unambiguous alphanumeric characters (omits 0/O, 1/l/I) for readable terminal credentials.
const (
	usernameAlphabet = "abcdefghjkmnpqrstuvwxyz23456789"
	passwordAlphabet = "abcdefghjkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	usernameSuffix   = 6
	passwordLength   = 16
)

// Credentials holds plaintext temporary login credentials returned once for terminal display.
type Credentials struct {
	Username string
	Password string
}

// Session represents an authenticated browser session independent of credential rotation.
type Session struct {
	ID        string
	CSRFToken string
	ExpiresAt time.Time
}

type hashedCredentials struct {
	salt         [16]byte
	usernameHash [32]byte
	passwordHash [32]byte
}

// Manager coordinates credential rotation, verification, rate limiting, and active sessions.
type Manager struct {
	mu         sync.RWMutex
	creds      hashedCredentials
	sessions   map[string]Session
	sessionTTL time.Duration
	limiter    *rateLimiter
	now        func() time.Time
}

// NewManager initializes a Manager with freshly generated random credentials.
func NewManager(sessionTTL time.Duration) (*Manager, Credentials, error) {
	return newManagerWithClock(sessionTTL, time.Now)
}

func newManagerWithClock(sessionTTL time.Duration, now func() time.Time) (*Manager, Credentials, error) {
	if sessionTTL <= 0 {
		sessionTTL = 30 * time.Minute
	}
	m := &Manager{
		sessions:   make(map[string]Session),
		sessionTTL: sessionTTL,
		limiter:    newRateLimiter(now),
		now:        now,
	}

	creds, err := m.Rotate()
	if err != nil {
		return nil, Credentials{}, err
	}
	return m, creds, nil
}

// Rotate replaces the active login credentials without invalidating existing sessions.
func (m *Manager) Rotate() (Credentials, error) {
	creds, err := generateCredentials()
	if err != nil {
		return Credentials{}, err
	}

	hashed, err := hashCredentials(creds)
	if err != nil {
		return Credentials{}, err
	}

	m.mu.Lock()
	m.creds = hashed
	m.mu.Unlock()

	return creds, nil
}

// Authenticate verifies login credentials for clientIP and returns a new Session on success.
func (m *Manager) Authenticate(clientIP, username, password string) (Session, error) {
	if allowed, retryAfter := m.limiter.allow(clientIP); !allowed {
		return Session{}, &RateLimitError{RetryAfter: retryAfter}
	}

	m.mu.RLock()
	current := m.creds
	m.mu.RUnlock()

	if !verifyCredentials(current, username, password) {
		m.limiter.recordFailure(clientIP)
		return Session{}, ErrInvalidCredentials
	}

	m.limiter.reset(clientIP)

	sessionID, err := randomToken(32)
	if err != nil {
		return Session{}, err
	}
	csrfToken, err := randomToken(32)
	if err != nil {
		return Session{}, err
	}

	sess := Session{
		ID:        sessionID,
		CSRFToken: csrfToken,
		ExpiresAt: m.now().Add(m.sessionTTL),
	}

	m.mu.Lock()
	m.pruneExpiredLocked()
	m.sessions[sess.ID] = sess
	m.mu.Unlock()

	return sess, nil
}

// ValidateSession returns the active Session if token exists and has not expired.
func (m *Manager) ValidateSession(token string) (Session, bool) {
	if token == "" {
		return Session{}, false
	}

	m.mu.RLock()
	sess, ok := m.sessions[token]
	m.mu.RUnlock()
	if !ok {
		return Session{}, false
	}

	if !m.now().Before(sess.ExpiresAt) {
		m.RevokeSession(token)
		return Session{}, false
	}

	return sess, true
}

// RevokeSession removes a single session (e.g. on logout).
func (m *Manager) RevokeSession(token string) {
	if token == "" {
		return
	}
	m.mu.Lock()
	delete(m.sessions, token)
	m.mu.Unlock()
}

// RevokeAll clears all active sessions and zeroes stored credential hashes on shutdown.
func (m *Manager) RevokeAll() {
	m.mu.Lock()
	clear(m.sessions)
	m.creds = hashedCredentials{}
	m.mu.Unlock()
}

func (m *Manager) pruneExpiredLocked() {
	now := m.now()
	for id, sess := range m.sessions {
		if !now.Before(sess.ExpiresAt) {
			delete(m.sessions, id)
		}
	}
}

func generateCredentials() (Credentials, error) {
	suffix, err := randomFromAlphabet(usernameAlphabet, usernameSuffix)
	if err != nil {
		return Credentials{}, fmt.Errorf("generate username: %w", err)
	}
	password, err := randomFromAlphabet(passwordAlphabet, passwordLength)
	if err != nil {
		return Credentials{}, fmt.Errorf("generate password: %w", err)
	}
	return Credentials{
		Username: "flix-" + suffix,
		Password: password,
	}, nil
}

func randomFromAlphabet(alphabet string, length int) (string, error) {
	out := make([]byte, length)
	max := big.NewInt(int64(len(alphabet)))
	for i := range out {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		out[i] = alphabet[n.Int64()]
	}
	return string(out), nil
}

func randomToken(numBytes int) (string, error) {
	buf := make([]byte, numBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate random token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func hashCredentials(creds Credentials) (hashedCredentials, error) {
	var out hashedCredentials
	if _, err := rand.Read(out.salt[:]); err != nil {
		return hashedCredentials{}, fmt.Errorf("generate salt: %w", err)
	}
	out.usernameHash = saltedDigest(out.salt, "user", creds.Username)
	out.passwordHash = saltedDigest(out.salt, "pass", creds.Password)
	return out, nil
}

func verifyCredentials(stored hashedCredentials, username, password string) bool {
	// Reject empty/uninitialized credentials (e.g., after RevokeAll).
	if username == "" || password == "" {
		return false
	}
	userHash := saltedDigest(stored.salt, "user", username)
	passHash := saltedDigest(stored.salt, "pass", password)

	userMatch := subtle.ConstantTimeCompare(stored.usernameHash[:], userHash[:]) == 1
	passMatch := subtle.ConstantTimeCompare(stored.passwordHash[:], passHash[:]) == 1
	return userMatch && passMatch
}

func saltedDigest(salt [16]byte, domain, value string) [32]byte {
	h := sha256.New()
	h.Write(salt[:])
	h.Write([]byte(domain))
	h.Write([]byte{0})
	h.Write([]byte(value))
	var sum [32]byte
	copy(sum[:], h.Sum(nil))
	return sum
}
