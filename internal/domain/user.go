package domain

import (
	"strings"
	"time"
	"unicode/utf8"
)

type Role string

const (
	RoleAdmin  Role = "admin"
	RoleMaster Role = "master"
)

type User struct {
	ID          int64
	Login       string
	DisplayName string
	Role        Role
	Locale      string
	Active      bool
	CreatedAt   time.Time
}

func (u User) IsAdmin() bool { return u.Role == RoleAdmin }

// Scope: every user works in their own area (an admin is a master too).
func (u User) Scope() Scope { return Scope{MasterID: u.ID} }

type Session struct {
	ID         int64
	UserID     int64
	CreatedAt  time.Time
	LastSeenAt time.Time
	ExpiresAt  time.Time
	UserAgent  string
	IP         string
}

const (
	MinPasswordLen = 10
	MaxLoginLen    = 64
)

type NewUser struct {
	Login       string
	DisplayName string
	Password    string
	Role        Role
	Locale      string
}

func (n *NewUser) Normalize() {
	n.Login = strings.TrimSpace(n.Login)
	n.DisplayName = strings.TrimSpace(n.DisplayName)
}

func (n NewUser) Validate() error {
	fe := FieldErrors{}
	if l := utf8.RuneCountInString(n.Login); l < 3 || l > MaxLoginLen || strings.ContainsAny(n.Login, " \t") {
		fe.Add("login", "err.login")
	}
	if n.DisplayName == "" {
		fe.Add("display_name", "err.required")
	}
	if err := ValidatePassword(n.Password); err != nil {
		fe.Add("password", "err.password_short")
	}
	if n.Role != RoleAdmin && n.Role != RoleMaster {
		fe.Add("role", "err.required")
	}
	return fe.Err()
}

func ValidatePassword(p string) error {
	if utf8.RuneCountInString(p) < MinPasswordLen {
		return FieldErrors{"password": "err.password_short"}
	}
	return nil
}
