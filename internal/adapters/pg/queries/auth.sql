-- name: CreateUser :one
INSERT INTO users (login, password_hash, display_name, role, locale)
VALUES ($1, $2, $3, $4, $5)
RETURNING id, login, display_name, role, locale, active, created_at;

-- name: UserByLogin :one
SELECT id, login, display_name, role, locale, active, created_at, password_hash
FROM users WHERE lower(login) = lower($1);

-- name: UserByID :one
SELECT id, login, display_name, role, locale, active, created_at FROM users WHERE id = $1;

-- name: ListUsers :many
SELECT id, login, display_name, role, locale, active, created_at FROM users ORDER BY lower(login);

-- name: SetUserActive :execrows
UPDATE users SET active = $2 WHERE id = $1;

-- name: SetPassword :execrows
UPDATE users SET password_hash = $2 WHERE id = $1;

-- name: PasswordHash :one
SELECT password_hash FROM users WHERE id = $1;

-- name: SetLocale :execrows
UPDATE users SET locale = $2 WHERE id = $1;

-- name: CreateSession :one
INSERT INTO sessions (token_hash, user_id, created_at, last_seen_at, expires_at, user_agent, ip)
VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id;

-- name: SessionByToken :one
SELECT s.id, s.user_id, s.created_at, s.last_seen_at, s.expires_at, s.user_agent, s.ip,
       u.login, u.display_name, u.role, u.locale, u.active, u.created_at AS user_created_at
FROM sessions s JOIN users u ON u.id = s.user_id
WHERE s.token_hash = $1;

-- name: TouchSession :exec
UPDATE sessions SET last_seen_at = $2, expires_at = $3 WHERE id = $1;

-- name: DeleteSession :exec
DELETE FROM sessions WHERE user_id = $1 AND id = $2;

-- name: DeleteUserSessions :exec
DELETE FROM sessions WHERE user_id = $1 AND id <> $2;

-- name: ListSessions :many
SELECT id, user_id, created_at, last_seen_at, expires_at, user_agent, ip
FROM sessions WHERE user_id = $1 AND expires_at > $2 ORDER BY last_seen_at DESC;

-- name: DeleteExpiredSessions :execrows
DELETE FROM sessions WHERE expires_at <= $1;

-- name: CountActiveSessions :one
SELECT count(*) FROM sessions WHERE expires_at > now();
