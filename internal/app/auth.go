package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"gearboxcrm/internal/domain"
)

type AuthConfig struct {
	IdleTTL     time.Duration
	AbsoluteTTL time.Duration
}

// AuthService: login, sessions and account management.
type AuthService struct {
	users    UserRepo
	sessions SessionRepo
	hasher   PasswordHasher
	tx       TxManager
	clock    Clock
	cfg      AuthConfig
	byLogin  *throttle     // failures per login+IP
	byIP     *throttle     // failures per IP: trying many logins
	slots    chan struct{} // concurrent password checks (each takes ~19 MB for argon2id)
}

const (
	loginFails    = 5
	ipFails       = 30
	failWindow    = 15 * time.Minute
	loginParallel = 2
)

func NewAuthService(u UserRepo, s SessionRepo, h PasswordHasher, tx TxManager, c Clock, cfg AuthConfig) *AuthService {
	return &AuthService{users: u, sessions: s, hasher: h, tx: tx, clock: c, cfg: cfg,
		byLogin: newThrottle(loginFails, failWindow), byIP: newThrottle(ipFails, failWindow),
		slots: make(chan struct{}, loginParallel)}
}

// LoginResult carries the raw session token for the cookie.
type LoginResult struct {
	Token string
	User  domain.User
}

func HashToken(token string) []byte { h := sha256.Sum256([]byte(token)); return h[:] }

func newToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// Login verifies credentials. Unknown login and wrong password are indistinguishable.
func (a *AuthService) Login(ctx context.Context, login, password, userAgent, ip string) (LoginResult, error) {
	login = strings.TrimSpace(login)
	if utf8.RuneCountInString(login) > domain.MaxLoginLen { // no such account; do not store the key
		return LoginResult{}, domain.ErrUnauthorized
	}
	// The slot is taken before the limit check, so parallel attempts cannot slip past the limit.
	select {
	case a.slots <- struct{}{}:
		defer func() { <-a.slots }()
	case <-ctx.Done():
		return LoginResult{}, ctx.Err()
	}
	key := strings.ToLower(login) + "|" + ip
	now := a.clock.Now()
	if a.byLogin.blocked(key, now) || a.byIP.blocked(ip, now) {
		return LoginResult{}, domain.ErrThrottled
	}
	u, hash, err := a.users.UserByLogin(ctx, login)
	if errors.Is(err, domain.ErrNotFound) {
		hash = dummyHash // equalize timing
	} else if err != nil {
		return LoginResult{}, err
	}
	ok, verr := a.hasher.Verify(password, hash)
	if err != nil || verr != nil || !ok || !u.Active {
		a.byLogin.fail(key, now)
		a.byIP.fail(ip, now)
		return LoginResult{}, domain.ErrUnauthorized
	}
	a.byLogin.reset(key)
	token, err := newToken()
	if err != nil {
		return LoginResult{}, err
	}
	s := domain.Session{UserID: u.ID, CreatedAt: now, LastSeenAt: now, ExpiresAt: a.expiry(now, now),
		UserAgent: truncate(userAgent, 200), IP: ip}
	if _, err := a.sessions.CreateSession(ctx, s, HashToken(token)); err != nil {
		return LoginResult{}, err
	}
	return LoginResult{Token: token, User: u}, nil
}

// dummyHash is a valid argon2id hash of a random string (constant-time miss path).
var dummyHash = "$argon2id$v=19$m=19456,t=2,p=1$c29tZXNhbHRzb21lc2FsdA$Zm9vYmFyYmF6cXV4Zm9vYmFyYmF6cXV4Zm9vYmFyYmE"

func (a *AuthService) expiry(created, now time.Time) time.Time {
	idle := now.Add(a.cfg.IdleTTL)
	abs := created.Add(a.cfg.AbsoluteTTL)
	if idle.Before(abs) {
		return idle
	}
	return abs
}

// Authenticate resolves a session token, sliding its idle expiry.
func (a *AuthService) Authenticate(ctx context.Context, token string) (domain.User, domain.Session, error) {
	if token == "" {
		return domain.User{}, domain.Session{}, domain.ErrUnauthorized
	}
	s, u, err := a.sessions.SessionByToken(ctx, HashToken(token))
	if errors.Is(err, domain.ErrNotFound) {
		return u, s, domain.ErrUnauthorized
	} else if err != nil {
		return u, s, err
	}
	now := a.clock.Now()
	if !now.Before(s.ExpiresAt) || !u.Active {
		_ = a.sessions.DeleteSession(ctx, u.ID, s.ID)
		return u, s, domain.ErrUnauthorized
	}
	if now.Sub(s.LastSeenAt) > time.Minute { // limit writes
		s.LastSeenAt, s.ExpiresAt = now, a.expiry(s.CreatedAt, now)
		if err := a.sessions.TouchSession(ctx, s.ID, s.LastSeenAt, s.ExpiresAt); err != nil {
			return u, s, err
		}
	}
	return u, s, nil
}

func (a *AuthService) Logout(ctx context.Context, u domain.User, sessionID int64) error {
	return a.sessions.DeleteSession(ctx, u.ID, sessionID)
}

func (a *AuthService) Sessions(ctx context.Context, u domain.User) ([]domain.Session, error) {
	return a.sessions.ListSessions(ctx, u.ID, a.clock.Now())
}

func (a *AuthService) RevokeSession(ctx context.Context, u domain.User, id int64) error {
	return a.sessions.DeleteSession(ctx, u.ID, id)
}

func (a *AuthService) RevokeOtherSessions(ctx context.Context, u domain.User, currentID int64) error {
	return a.sessions.DeleteUserSessions(ctx, u.ID, currentID)
}

// ChangePassword requires the current password; other sessions are terminated.
func (a *AuthService) ChangePassword(ctx context.Context, u domain.User, currentSession int64, oldPw, newPw string) error {
	hash, err := a.users.PasswordHash(ctx, u.ID)
	if err != nil {
		return err
	}
	if ok, _ := a.hasher.Verify(oldPw, hash); !ok {
		return domain.FieldErrors{"old_password": "err.password_wrong"}
	}
	if err := domain.ValidatePassword(newPw); err != nil {
		return domain.FieldErrors{"new_password": "err.password_short"}
	}
	h, err := a.hasher.Hash(newPw)
	if err != nil {
		return err
	}
	return a.savePassword(ctx, u.ID, h, currentSession)
}

// savePassword stores the hash and terminates the user's sessions (except one) atomically:
// a new password must never leave old sessions alive.
func (a *AuthService) savePassword(ctx context.Context, userID int64, hash string, exceptSession int64) error {
	return a.tx.Do(ctx, func(ctx context.Context) error {
		if err := a.users.SetPassword(ctx, userID, hash); err != nil {
			return err
		}
		return a.sessions.DeleteUserSessions(ctx, userID, exceptSession)
	})
}

func (a *AuthService) SetLocale(ctx context.Context, u domain.User, locale string) error {
	if locale != "ru" && locale != "en" {
		return domain.FieldErrors{"locale": "err.required"}
	}
	return a.users.SetLocale(ctx, u.ID, locale)
}

// ---- administration ----

func requireAdmin(actor domain.User) error {
	if !actor.IsAdmin() {
		return domain.ErrForbidden
	}
	return nil
}

// CreateUser is for admins; Bootstrap (CLI) passes a zero actor via CreateFirstAdmin.
func (a *AuthService) CreateUser(ctx context.Context, actor domain.User, n domain.NewUser) (domain.User, error) {
	if err := requireAdmin(actor); err != nil {
		return domain.User{}, err
	}
	return a.createUser(ctx, n)
}

// CreateUserCLI is used by the `user create` command (operator has shell access).
func (a *AuthService) CreateUserCLI(ctx context.Context, n domain.NewUser) (domain.User, error) {
	return a.createUser(ctx, n)
}

func (a *AuthService) createUser(ctx context.Context, n domain.NewUser) (domain.User, error) {
	n.Normalize()
	if n.Locale == "" {
		n.Locale = "ru"
	}
	if err := n.Validate(); err != nil {
		return domain.User{}, err
	}
	h, err := a.hasher.Hash(n.Password)
	if err != nil {
		return domain.User{}, err
	}
	u, err := a.users.CreateUser(ctx, n, h)
	if errors.Is(err, domain.ErrConflict) {
		return u, domain.FieldErrors{"login": "err.login_taken"}
	}
	return u, err
}

func (a *AuthService) ListUsers(ctx context.Context, actor domain.User) ([]domain.User, error) {
	if err := requireAdmin(actor); err != nil {
		return nil, err
	}
	return a.users.ListUsers(ctx)
}

// SetActive blocks/unblocks an account; blocking terminates all its sessions.
func (a *AuthService) SetActive(ctx context.Context, actor domain.User, id int64, active bool) error {
	if err := requireAdmin(actor); err != nil {
		return err
	}
	if id == actor.ID && !active {
		return fmt.Errorf("cannot block yourself: %w", domain.ErrForbidden)
	}
	return a.tx.Do(ctx, func(ctx context.Context) error {
		if err := a.users.SetUserActive(ctx, id, active); err != nil || active {
			return err
		}
		return a.sessions.DeleteUserSessions(ctx, id, 0)
	})
}

// ResetPassword sets a new password and terminates all the user's sessions.
func (a *AuthService) ResetPassword(ctx context.Context, actor domain.User, id int64, pw string) error {
	if err := requireAdmin(actor); err != nil {
		return err
	}
	return a.setPassword(ctx, id, pw)
}

// ResetPasswordCLI is for the operator (`user passwd`).
func (a *AuthService) ResetPasswordCLI(ctx context.Context, login, pw string) error {
	u, _, err := a.users.UserByLogin(ctx, login)
	if err != nil {
		return err
	}
	return a.setPassword(ctx, u.ID, pw)
}

func (a *AuthService) setPassword(ctx context.Context, id int64, pw string) error {
	if err := domain.ValidatePassword(pw); err != nil {
		return err
	}
	h, err := a.hasher.Hash(pw)
	if err != nil {
		return err
	}
	return a.savePassword(ctx, id, h, 0)
}

// PurgeExpired deletes expired sessions and forgets old failed logins (run periodically).
func (a *AuthService) PurgeExpired(ctx context.Context) (int64, error) {
	now := a.clock.Now()
	a.byLogin.purge(now)
	a.byIP.purge(now)
	return a.sessions.DeleteExpiredSessions(ctx, now)
}

// truncate cuts s to at most n bytes of valid UTF-8 (PostgreSQL rejects anything else).
func truncate(s string, n int) string {
	return strings.ToValidUTF8(s[:min(len(s), n)], "")
}

// throttle: in-memory failed-login limiter (single instance is enough).
type throttle struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	fails  map[string][]time.Time
}

func newThrottle(max int, window time.Duration) *throttle {
	return &throttle{max: max, window: window, fails: map[string][]time.Time{}}
}

func (t *throttle) recent(key string, now time.Time) []time.Time {
	var keep []time.Time
	for _, at := range t.fails[key] {
		if now.Sub(at) < t.window {
			keep = append(keep, at)
		}
	}
	if len(keep) == 0 {
		delete(t.fails, key)
	} else {
		t.fails[key] = keep
	}
	return keep
}

func (t *throttle) blocked(key string, now time.Time) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.recent(key, now)) >= t.max
}

func (t *throttle) fail(key string, now time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.fails[key] = append(t.recent(key, now), now)
}

// purge drops keys without recent failures: otherwise they stay until the same key comes again.
func (t *throttle) purge(now time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for key := range t.fails {
		t.recent(key, now)
	}
}

func (t *throttle) reset(key string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.fails, key)
}
