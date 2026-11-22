package pg

import (
	"context"
	"time"

	"gearboxcrm/internal/adapters/pg/db"
	"gearboxcrm/internal/domain"
)

// Users implements app.UserRepo and app.SessionRepo.
type Users struct{ *DB }

func user(id int64, login, name, role, locale string, active bool, created time.Time) domain.User {
	return domain.User{ID: id, Login: login, DisplayName: name, Role: domain.Role(role), Locale: locale, Active: active, CreatedAt: created}
}

func (r Users) CreateUser(ctx context.Context, n domain.NewUser, hash string) (domain.User, error) {
	u, err := r.q(ctx).CreateUser(ctx, db.CreateUserParams{Login: n.Login, PasswordHash: hash, DisplayName: n.DisplayName,
		Role: string(n.Role), Locale: n.Locale})
	if err != nil {
		return domain.User{}, mapErr(err)
	}
	return user(u.ID, u.Login, u.DisplayName, u.Role, u.Locale, u.Active, u.CreatedAt), nil
}

func (r Users) UserByLogin(ctx context.Context, login string) (domain.User, string, error) {
	u, err := r.q(ctx).UserByLogin(ctx, login)
	if err != nil {
		return domain.User{}, "", mapErr(err)
	}
	return user(u.ID, u.Login, u.DisplayName, u.Role, u.Locale, u.Active, u.CreatedAt), u.PasswordHash, nil
}

func (r Users) UserByID(ctx context.Context, id int64) (domain.User, error) {
	u, err := r.q(ctx).UserByID(ctx, id)
	if err != nil {
		return domain.User{}, mapErr(err)
	}
	return user(u.ID, u.Login, u.DisplayName, u.Role, u.Locale, u.Active, u.CreatedAt), nil
}

func (r Users) ListUsers(ctx context.Context) ([]domain.User, error) {
	rs, err := r.q(ctx).ListUsers(ctx)
	if err != nil {
		return nil, mapErr(err)
	}
	out := make([]domain.User, len(rs))
	for i, u := range rs {
		out[i] = user(u.ID, u.Login, u.DisplayName, u.Role, u.Locale, u.Active, u.CreatedAt)
	}
	return out, nil
}

func (r Users) SetUserActive(ctx context.Context, id int64, active bool) error {
	return rows(r.q(ctx).SetUserActive(ctx, db.SetUserActiveParams{ID: id, Active: active}))
}

func (r Users) SetPassword(ctx context.Context, id int64, hash string) error {
	return rows(r.q(ctx).SetPassword(ctx, db.SetPasswordParams{ID: id, PasswordHash: hash}))
}

func (r Users) PasswordHash(ctx context.Context, id int64) (string, error) {
	h, err := r.q(ctx).PasswordHash(ctx, id)
	return h, mapErr(err)
}

func (r Users) SetLocale(ctx context.Context, id int64, locale string) error {
	return rows(r.q(ctx).SetLocale(ctx, db.SetLocaleParams{ID: id, Locale: locale}))
}

func (r Users) CreateSession(ctx context.Context, s domain.Session, tokenHash []byte) (int64, error) {
	id, err := r.q(ctx).CreateSession(ctx, db.CreateSessionParams{TokenHash: tokenHash, UserID: s.UserID, CreatedAt: s.CreatedAt,
		LastSeenAt: s.LastSeenAt, ExpiresAt: s.ExpiresAt, UserAgent: s.UserAgent, Ip: s.IP})
	return id, mapErr(err)
}

func (r Users) SessionByToken(ctx context.Context, tokenHash []byte) (domain.Session, domain.User, error) {
	s, err := r.q(ctx).SessionByToken(ctx, tokenHash)
	if err != nil {
		return domain.Session{}, domain.User{}, mapErr(err)
	}
	return domain.Session{ID: s.ID, UserID: s.UserID, CreatedAt: s.CreatedAt, LastSeenAt: s.LastSeenAt, ExpiresAt: s.ExpiresAt,
			UserAgent: s.UserAgent, IP: s.Ip},
		user(s.UserID, s.Login, s.DisplayName, s.Role, s.Locale, s.Active, s.UserCreatedAt), nil
}

func (r Users) TouchSession(ctx context.Context, id int64, lastSeen, expires time.Time) error {
	return mapErr(r.q(ctx).TouchSession(ctx, db.TouchSessionParams{ID: id, LastSeenAt: lastSeen, ExpiresAt: expires}))
}

func (r Users) DeleteSession(ctx context.Context, userID, id int64) error {
	return mapErr(r.q(ctx).DeleteSession(ctx, db.DeleteSessionParams{UserID: userID, ID: id}))
}

func (r Users) DeleteUserSessions(ctx context.Context, userID, exceptID int64) error {
	return mapErr(r.q(ctx).DeleteUserSessions(ctx, db.DeleteUserSessionsParams{UserID: userID, ID: exceptID}))
}

func (r Users) ListSessions(ctx context.Context, userID int64, now time.Time) ([]domain.Session, error) {
	rs, err := r.q(ctx).ListSessions(ctx, db.ListSessionsParams{UserID: userID, ExpiresAt: now})
	if err != nil {
		return nil, mapErr(err)
	}
	out := make([]domain.Session, len(rs))
	for i, s := range rs {
		out[i] = domain.Session{ID: s.ID, UserID: s.UserID, CreatedAt: s.CreatedAt, LastSeenAt: s.LastSeenAt,
			ExpiresAt: s.ExpiresAt, UserAgent: s.UserAgent, IP: s.Ip}
	}
	return out, nil
}

func (r Users) DeleteExpiredSessions(ctx context.Context, now time.Time) (int64, error) {
	n, err := r.q(ctx).DeleteExpiredSessions(ctx, now)
	return n, mapErr(err)
}

func (r Users) CountActiveSessions(ctx context.Context) (int64, error) {
	n, err := r.q(ctx).CountActiveSessions(ctx)
	return n, mapErr(err)
}
