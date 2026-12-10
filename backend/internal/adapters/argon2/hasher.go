// Package argon2 implements domain.PasswordHasher using Argon2id in PHC format.
package argon2

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

const (
	// Approved Argon2id parameters from design §10 (m=19 MiB, t=2, p=1).
	MemoryKiB uint32 = 19 * 1024
	Time      uint32 = 2
	Threads   uint8  = 1
	SaltLen          = 16
	KeyLen    uint32 = 32

	// MaxConcurrency bounds simultaneous Argon2id derivations (design §10).
	MaxConcurrency = 2

	maxVerifyMemoryKiB uint32 = 64 * 1024 // 64 MiB safety bound on stored hashes
	maxVerifyTime      uint32 = 4
	maxVerifyThreads   uint8  = 4
	minVerifySaltLen          = 8
	minVerifyKeyLen           = 16
	maxVerifyKeyLen           = 64
)

var _ domain.PasswordHasher = (*Hasher)(nil)

type deriveFunc func(password, salt []byte, time, memory uint32, threads uint8, keyLen uint32) []byte

// Hasher encodes and verifies Argon2id password hashes behind a bounded concurrency semaphore.
type Hasher struct {
	sem     chan struct{}
	memory  uint32
	time    uint32
	threads uint8
	saltLen int
	keyLen  uint32
	derive  deriveFunc
}

// New returns a Hasher configured with the approved Argon2id parameters and a concurrency bound of 2.
func New() *Hasher {
	return &Hasher{
		sem:     make(chan struct{}, MaxConcurrency),
		memory:  MemoryKiB,
		time:    Time,
		threads: Threads,
		saltLen: SaltLen,
		keyLen:  KeyLen,
		derive:  argon2.IDKey,
	}
}

func (h *Hasher) acquire(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case h.sem <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (h *Hasher) release() {
	<-h.sem
}

// Hash derives an Argon2id verifier for password and returns it in PHC string format.
func (h *Hasher) Hash(ctx context.Context, password string) (string, error) {
	if err := h.acquire(ctx); err != nil {
		return "", fmt.Errorf("acquiring password hasher slot: %w", err)
	}
	defer h.release()

	salt := make([]byte, h.saltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generating salt: %w", err)
	}
	key := h.derive([]byte(password), salt, h.time, h.memory, h.threads, h.keyLen)
	encoded := fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version,
		h.memory,
		h.time,
		h.threads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key),
	)
	return encoded, nil
}

// Verify checks password against a PHC-encoded Argon2id verifier using constant-time comparison.
func (h *Hasher) Verify(ctx context.Context, password, encodedHash string) (bool, error) {
	parsed, err := parsePHC(encodedHash)
	if err != nil {
		return false, fmt.Errorf("parsing password hash: %w", err)
	}
	if err := h.acquire(ctx); err != nil {
		return false, fmt.Errorf("acquiring password hasher slot: %w", err)
	}
	defer h.release()

	computed := h.derive([]byte(password), parsed.salt, parsed.time, parsed.memory, parsed.threads, uint32(len(parsed.hash)))
	return subtle.ConstantTimeCompare(computed, parsed.hash) == 1, nil
}

type parsedHash struct {
	memory  uint32
	time    uint32
	threads uint8
	salt    []byte
	hash    []byte
}

func parsePHC(encoded string) (parsedHash, error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" {
		return parsedHash{}, errors.New("unsupported hash format")
	}
	verStr, ok := strings.CutPrefix(parts[2], "v=")
	if !ok {
		return parsedHash{}, errors.New("missing argon2 version")
	}
	ver, err := strconv.Atoi(verStr)
	if err != nil || ver != argon2.Version {
		return parsedHash{}, errors.New("unsupported argon2 version")
	}

	params := strings.Split(parts[3], ",")
	if len(params) != 3 {
		return parsedHash{}, errors.New("invalid parameter list")
	}
	mStr, okM := strings.CutPrefix(params[0], "m=")
	tStr, okT := strings.CutPrefix(params[1], "t=")
	pStr, okP := strings.CutPrefix(params[2], "p=")
	if !okM || !okT || !okP {
		return parsedHash{}, errors.New("invalid parameter keys")
	}
	m, errM := strconv.ParseUint(mStr, 10, 32)
	t, errT := strconv.ParseUint(tStr, 10, 32)
	p, errP := strconv.ParseUint(pStr, 10, 8)
	if errM != nil || errT != nil || errP != nil || m == 0 || t == 0 || p == 0 {
		return parsedHash{}, errors.New("invalid parameter values")
	}
	if uint32(m) > maxVerifyMemoryKiB || uint32(t) > maxVerifyTime || uint8(p) > maxVerifyThreads {
		return parsedHash{}, errors.New("parameter values exceed limits")
	}

	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(salt) < minVerifySaltLen {
		return parsedHash{}, errors.New("invalid salt")
	}
	hash, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(hash) < minVerifyKeyLen || len(hash) > maxVerifyKeyLen {
		return parsedHash{}, errors.New("invalid digest")
	}

	return parsedHash{
		memory:  uint32(m),
		time:    uint32(t),
		threads: uint8(p),
		salt:    salt,
		hash:    hash,
	}, nil
}
