package web

import (
	"errors"
	"net/http"

	"gearboxcrm/internal/domain"
	"gearboxcrm/internal/platform/i18n"
	"gearboxcrm/internal/platform/metrics"
)

func (s *Server) loginPage(w http.ResponseWriter, r *http.Request) {
	if _, ok := userFrom(r); ok {
		redirect(w, r, "/")
		return
	}
	v := s.view(r, "", nil)
	v.Title = s.T(r, "login.title")
	s.render(w, r, http.StatusOK, "login", v)
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	f := parseForm(r)
	res, err := s.svc.Auth.Login(r.Context(), f.str("login"), f.r.PostForm.Get("password"), r.UserAgent(), clientIP(r))
	if err != nil {
		v := s.view(r, "", nil)
		v.Title = s.T(r, "login.title")
		v.Form = r.PostForm
		v.Form.Del("password")
		code := http.StatusUnauthorized
		switch {
		case errors.Is(err, domain.ErrThrottled):
			v.Error, code = s.T(r, "login.throttled"), http.StatusTooManyRequests
			metrics.Logins.WithLabelValues("throttled").Inc()
		case errors.Is(err, domain.ErrUnauthorized):
			v.Error = s.T(r, "login.bad")
			metrics.Logins.WithLabelValues("bad").Inc()
		default:
			s.fail(w, r, err)
			return
		}
		s.render(w, r, code, "login", v)
		return
	}
	metrics.Logins.WithLabelValues("ok").Inc()
	s.setSession(w, res.Token)
	redirect(w, r, "/")
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	u, _ := userFrom(r)
	_ = s.svc.Auth.Logout(r.Context(), u, sessionFrom(r).ID)
	s.clearSession(w)
	redirect(w, r, "/login")
}

// setLocale switches the language: cookie for anonymous users, profile for signed-in ones.
func (s *Server) setLocale(w http.ResponseWriter, r *http.Request) {
	f := parseForm(r)
	l, ok := i18n.Parse(f.str("lang"))
	if !ok {
		http.Error(w, "bad language", http.StatusBadRequest)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: langCookie, Value: string(l), Path: "/", MaxAge: 365 * 24 * 3600, SameSite: http.SameSiteLaxMode})
	if u, ok := userFrom(r); ok {
		if err := s.svc.Auth.SetLocale(r.Context(), u, string(l)); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	redirect(w, r, backTo(r, "/"))
}

type profileData struct {
	Sessions  []domain.Session
	CurrentID int64
}

func (s *Server) profile(w http.ResponseWriter, r *http.Request) {
	s.renderProfile(w, r, http.StatusOK, nil)
}

func (s *Server) renderProfile(w http.ResponseWriter, r *http.Request, code int, fe domain.FieldErrors) {
	u, _ := userFrom(r)
	sess, err := s.svc.Auth.Sessions(r.Context(), u)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	v := s.view(r, "profile", profileData{Sessions: sess, CurrentID: sessionFrom(r).ID})
	v.Title = s.T(r, "profile.title")
	v.Errors = fe
	s.render(w, r, code, "profile", v)
}

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) {
	f := parseForm(r)
	u, _ := userFrom(r)
	err := s.svc.Auth.ChangePassword(r.Context(), u, sessionFrom(r).ID, r.PostForm.Get("old_password"), r.PostForm.Get("new_password"))
	if fe, ok := isFieldErr(err); ok {
		s.renderProfile(w, r, http.StatusUnprocessableEntity, fe)
		return
	} else if err != nil {
		s.fail(w, r, err)
		return
	}
	_ = f
	setFlash(w, "flash.password_changed")
	redirect(w, r, "/profile")
}

func (s *Server) revokeSession(w http.ResponseWriter, r *http.Request) {
	u, _ := userFrom(r)
	if err := s.svc.Auth.RevokeSession(r.Context(), u, pathID(r, "id")); err != nil {
		s.fail(w, r, err)
		return
	}
	redirect(w, r, "/profile")
}

func (s *Server) revokeOtherSessions(w http.ResponseWriter, r *http.Request) {
	u, _ := userFrom(r)
	if err := s.svc.Auth.RevokeOtherSessions(r.Context(), u, sessionFrom(r).ID); err != nil {
		s.fail(w, r, err)
		return
	}
	setFlash(w, "flash.sessions_revoked")
	redirect(w, r, "/profile")
}

// ---- admin ----

func (s *Server) users(w http.ResponseWriter, r *http.Request) {
	s.renderUsers(w, r, http.StatusOK, nil, nil)
}

func (s *Server) renderUsers(w http.ResponseWriter, r *http.Request, code int, fe domain.FieldErrors, form map[string][]string) {
	u, _ := userFrom(r)
	list, err := s.svc.Auth.ListUsers(r.Context(), u)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	v := s.view(r, "users", list)
	v.Title = s.T(r, "users.title")
	v.Errors = fe
	if form != nil {
		v.Form = form
		v.Form.Del("password")
	}
	s.render(w, r, code, "users", v)
}

func (s *Server) createUser(w http.ResponseWriter, r *http.Request) {
	f := parseForm(r)
	actor, _ := userFrom(r)
	role := domain.RoleMaster
	if f.str("role") == "admin" {
		role = domain.RoleAdmin
	}
	_, err := s.svc.Auth.CreateUser(r.Context(), actor, domain.NewUser{Login: f.str("login"), DisplayName: f.str("display_name"),
		Password: r.PostForm.Get("password"), Role: role, Locale: f.str("locale")})
	if fe, ok := isFieldErr(err); ok {
		s.renderUsers(w, r, http.StatusUnprocessableEntity, fe, r.PostForm)
		return
	} else if err != nil {
		s.fail(w, r, err)
		return
	}
	setFlash(w, "flash.user_created")
	redirect(w, r, "/admin/users")
}

func (s *Server) setUserActive(w http.ResponseWriter, r *http.Request) {
	f := parseForm(r)
	actor, _ := userFrom(r)
	if err := s.svc.Auth.SetActive(r.Context(), actor, pathID(r, "id"), f.bool("active")); err != nil {
		s.fail(w, r, err)
		return
	}
	redirect(w, r, "/admin/users")
}

func (s *Server) resetPassword(w http.ResponseWriter, r *http.Request) {
	_ = parseForm(r)
	actor, _ := userFrom(r)
	err := s.svc.Auth.ResetPassword(r.Context(), actor, pathID(r, "id"), r.PostForm.Get("password"))
	if fe, ok := isFieldErr(err); ok {
		s.renderUsers(w, r, http.StatusUnprocessableEntity, fe, nil)
		return
	} else if err != nil {
		s.fail(w, r, err)
		return
	}
	setFlash(w, "flash.password_reset")
	redirect(w, r, "/admin/users")
}
