package argon2

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestHashAndVerify(t *testing.T) {
	h := New()
	ctx := t.Context()

	password := "correct-horse-battery"
	encoded, err := h.Hash(ctx, password)
	if err != nil {
		t.Fatalf("Hash: %v", err)
	}
	if !strings.HasPrefix(encoded, "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Fatalf("unexpected PHC prefix: %q", encoded)
	}
	if strings.Contains(encoded, password) {
		t.Fatal("encoded hash contains plaintext password")
	}

	ok, err := h.Verify(ctx, password, encoded)
	if err != nil || !ok {
		t.Fatalf("Verify(correct) = %v, %v, want true, nil", ok, err)
	}

	ok, err = h.Verify(ctx, "wrong-password-123", encoded)
	if err != nil || ok {
		t.Fatalf("Verify(wrong) = %v, %v, want false, nil", ok, err)
	}

	// Two hashes of the same password must use distinct salts.
	second, err := h.Hash(ctx, password)
	if err != nil {
		t.Fatalf("Hash second: %v", err)
	}
	if second == encoded {
		t.Fatal("two hashes of the same password were identical")
	}
}

func TestVerifyRejectsMalformedPHC(t *testing.T) {
	h := New()
	cases := []string{
		"",
		"not-a-phc-string",
		"$bcrypt$v=19$m=19456,t=2,p=1$c2FsdA$aGFzaA",
		"$argon2id$v=18$m=19456,t=2,p=1$c2FsdA$aGFzaA",
		"$argon2id$v=19$m=0,t=2,p=1$c2FsdA$aGFzaA",
		"$argon2id$v=19$m=19456,t=0,p=1$c2FsdA$aGFzaA",
		"$argon2id$v=19$m=19456,t=2,p=0$c2FsdA$aGFzaA",
		"$argon2id$v=19$m=99999999,t=2,p=1$c2FsdA$aGFzaA",
		"$argon2id$v=19$m=65537,t=2,p=1$MTIzNDU2Nzg$MTIzNDU2Nzg5MDEyMzQ1Ng",
		"$argon2id$v=19$m=19456,t=5,p=1$MTIzNDU2Nzg$MTIzNDU2Nzg5MDEyMzQ1Ng",
		"$argon2id$v=19$m=19456,t=2,p=5$MTIzNDU2Nzg$MTIzNDU2Nzg5MDEyMzQ1Ng",
		"$argon2id$v=19$m=19456,t=2,p=1$c2hvcnQ$MTIzNDU2Nzg5MDEyMzQ1Ng",
		"$argon2id$v=19$m=19456,t=2,p=1$MTIzNDU2Nzg$c2hvcnQ",
		"$argon2id$v=19$m=19456,t=2,p=1$!!!$aGFzaA",
		"$argon2id$v=19$m=19456,t=2,p=1$c2FsdA$!!!",
		"$argon2id$v=19$m=19456,t=2,p=1$$aGFzaA",
		"$argon2id$v=19$m=19456,t=2,p=1$c2FsdA$",
	}
	for _, tc := range cases {
		ok, err := h.Verify(t.Context(), "password-123456", tc)
		if err == nil || ok {
			t.Errorf("Verify(%q) = %v, %v, want false, error", tc, ok, err)
		}
	}
}

func TestConcurrencyBoundedToTwo(t *testing.T) {
	var inFlight atomic.Int32
	var maxSeen atomic.Int32
	started := make(chan struct{}, 6)
	release := make(chan struct{})

	h := New()
	h.derive = func(password, salt []byte, timeCost, memory uint32, threads uint8, keyLen uint32) []byte {
		cur := inFlight.Add(1)
		for {
			prev := maxSeen.Load()
			if cur <= prev || maxSeen.CompareAndSwap(prev, cur) {
				break
			}
		}
		started <- struct{}{}
		<-release
		inFlight.Add(-1)
		return make([]byte, keyLen)
	}

	const total = 6
	var wg sync.WaitGroup
	errs := make(chan error, total)
	for range total {
		wg.Go(func() {
			_, err := h.Hash(t.Context(), "correct-horse-battery")
			errs <- err
		})
	}

	// Wait until 2 workers are inside derive, then verify a 3rd does not enter.
	<-started
	<-started
	select {
	case <-started:
		t.Fatal("a third worker entered derive while 2 were active")
	case <-time.After(30 * time.Millisecond):
	}

	// While both slots are occupied, a canceled context must fail promptly.
	waitCtx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if _, err := h.Hash(waitCtx, "correct-horse-battery"); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Hash with saturated semaphore = %v, want DeadlineExceeded", err)
	}

	close(release)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("worker Hash failed: %v", err)
		}
	}
	if got := maxSeen.Load(); got != MaxConcurrency {
		t.Errorf("max concurrent derivations = %d, want %d", got, MaxConcurrency)
	}
}

func TestCanceledContextFailsImmediately(t *testing.T) {
	h := New()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if _, err := h.Hash(ctx, "correct-horse-battery"); !errors.Is(err, context.Canceled) {
		t.Errorf("Hash(canceled) = %v, want context.Canceled", err)
	}
	encoded, err := h.Hash(t.Context(), "correct-horse-battery")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Verify(ctx, "correct-horse-battery", encoded); !errors.Is(err, context.Canceled) {
		t.Errorf("Verify(canceled) = %v, want context.Canceled", err)
	}
}
