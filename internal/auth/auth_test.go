package auth

import (
	"errors"
	"testing"
	"time"
)

func TestAuthenticateAndSessionSurvivesRotation(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	mgr, creds1, err := newManagerWithClock(30*time.Minute, func() time.Time { return now })
	if err != nil {
		t.Fatalf("newManagerWithClock failed: %v", err)
	}

	if creds1.Username == "" || len(creds1.Password) < 16 {
		t.Fatalf("unexpected generated credentials: %+v", creds1)
	}

	sess, err := mgr.Authenticate("127.0.0.1", creds1.Username, creds1.Password)
	if err != nil {
		t.Fatalf("Authenticate failed: %v", err)
	}

	// Rotate credentials; old credentials must fail, new must work, and session must stay valid.
	creds2, err := mgr.Rotate()
	if err != nil {
		t.Fatalf("Rotate failed: %v", err)
	}
	if creds2 == creds1 {
		t.Fatalf("Rotate produced identical credentials")
	}

	if _, err := mgr.Authenticate("127.0.0.1", creds1.Username, creds1.Password); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("old credentials err = %v, want ErrInvalidCredentials", err)
	}

	if _, ok := mgr.ValidateSession(sess.ID); !ok {
		t.Errorf("existing session invalidated by credential rotation")
	}

	sess2, err := mgr.Authenticate("127.0.0.1", creds2.Username, creds2.Password)
	if err != nil {
		t.Fatalf("Authenticate with rotated credentials failed: %v", err)
	}
	if sess2.ID == sess.ID {
		t.Errorf("expected unique session IDs")
	}
}

func TestSessionExpiryAndRevocation(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	mgr, creds, err := newManagerWithClock(10*time.Minute, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}

	sess, err := mgr.Authenticate("127.0.0.1", creds.Username, creds.Password)
	if err != nil {
		t.Fatal(err)
	}

	now = now.Add(10 * time.Minute)
	if _, ok := mgr.ValidateSession(sess.ID); ok {
		t.Errorf("expired session should not validate")
	}

	sess2, err := mgr.Authenticate("127.0.0.1", creds.Username, creds.Password)
	if err != nil {
		t.Fatal(err)
	}
	mgr.RevokeAll()
	if _, ok := mgr.ValidateSession(sess2.ID); ok {
		t.Errorf("session should be invalid after RevokeAll")
	}
	if _, err := mgr.Authenticate("127.0.0.1", creds.Username, creds.Password); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("credentials should be cleared after RevokeAll, got %v", err)
	}
}

func TestLoginRateLimiting(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	mgr, creds, err := newManagerWithClock(10*time.Minute, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}

	for i := 0; i < defaultMaxFailures; i++ {
		if _, err := mgr.Authenticate("10.0.0.5", creds.Username, "wrong-password"); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("attempt %d err = %v, want ErrInvalidCredentials", i+1, err)
		}
	}

	var rlErr *RateLimitError
	if _, err := mgr.Authenticate("10.0.0.5", creds.Username, creds.Password); !errors.As(err, &rlErr) {
		t.Fatalf("expected RateLimitError even with valid credentials during lockout, got %v", err)
	}

	// Different IP is unaffected.
	if _, err := mgr.Authenticate("10.0.0.6", creds.Username, creds.Password); err != nil {
		t.Fatalf("other IP should not be rate limited, got %v", err)
	}

	// Lockout expires after defaultLockoutDur.
	now = now.Add(defaultLockoutDur + time.Second)
	if _, err := mgr.Authenticate("10.0.0.5", creds.Username, creds.Password); err != nil {
		t.Fatalf("expected login to succeed after lockout expired, got %v", err)
	}
}
