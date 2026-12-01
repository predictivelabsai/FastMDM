package main

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/predictivelabsai/FastMDM/core"
	"github.com/predictivelabsai/FastMDM/core/auth"
	"github.com/predictivelabsai/FastMDM/core/model"
	"github.com/predictivelabsai/FastMDM/core/store"
	"github.com/predictivelabsai/FastMDM/web/views"
)

const sessionCookie = "fastmdm_session"

type ctxKey int

const userKey ctxKey = 1

func userFrom(r *http.Request) string {
	v, _ := r.Context().Value(userKey).(string)
	return v
}

// SeedAdmin makes sure the configured admin can sign in. The password is read
// from the environment, hashed with bcrypt, and only the hash is stored.
func SeedAdmin(ctx context.Context, st store.Store, email, password, hash string) (bool, error) {
	email = auth.NormalizeEmail(email)
	if email == "" || (password == "" && hash == "") {
		return false, nil
	}
	if hash == "" {
		if u, err := st.GetUser(ctx, email); err == nil && auth.CheckPassword(u.PasswordHash, password) {
			return true, nil // already current; avoid re-hashing on every start
		}
		h, err := auth.HashPassword(password)
		if err != nil {
			return false, err
		}
		hash = h
	}
	return true, st.UpsertUser(ctx, model.User{Email: email, PasswordHash: hash, Role: "admin"})
}

func (s *Server) cookieSecure() bool {
	v := os.Getenv("COOKIE_SECURE")
	return v == "true" || v == "1"
}

func (s *Server) setSession(w http.ResponseWriter, email string) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: s.Signer.Issue(email, time.Now()), Path: "/",
		HttpOnly: true, Secure: s.cookieSecure(), SameSite: http.SameSiteLaxMode,
		MaxAge: int(s.Signer.TTL.Seconds()),
	})
}

func (s *Server) clearSession(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", HttpOnly: true, Secure: s.cookieSecure(), SameSite: http.SameSiteLaxMode, MaxAge: -1})
}

// isPublic lists paths that work without a session.
func isPublic(p string) bool {
	switch p {
	case "/health", "/healthz", "/login", "/favicon.ico", "/robots.txt":
		return true
	}
	return strings.HasPrefix(p, "/static/")
}

// requireAuth redirects anonymous browsers to /login (401 for API-style requests).
func (s *Server) requireAuth(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isPublic(r.URL.Path) {
			h.ServeHTTP(w, r)
			return
		}
		email := ""
		if c, err := r.Cookie(sessionCookie); err == nil {
			if em, err := s.Signer.Verify(c.Value, time.Now()); err == nil {
				if _, err := s.Store.GetUser(r.Context(), em); err == nil {
					email = em
				}
			}
		}
		if email == "" {
			if r.Method != http.MethodGet || r.Header.Get("Accept") == "text/event-stream" || r.Header.Get("HX-Request") != "" || strings.HasPrefix(r.URL.Path, "/chat/") || strings.HasPrefix(r.URL.Path, "/artifacts/") {
				http.Error(w, "sign in required", http.StatusUnauthorized)
				return
			}
			next := r.URL.RequestURI()
			http.Redirect(w, r, "/login?next="+url.QueryEscape(next), http.StatusSeeOther)
			return
		}
		h.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userKey, email)))
	})
}

// sameOrigin rejects cross-site state-changing requests (CSRF). Browsers send
// Origin on POST; Sec-Fetch-Site is a fallback.
func sameOrigin(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions {
			h.ServeHTTP(w, r)
			return
		}
		if o := r.Header.Get("Origin"); o != "" && o != "null" {
			u, err := url.Parse(o)
			if err != nil || !strings.EqualFold(u.Host, r.Host) {
				http.Error(w, "cross-site request blocked", http.StatusForbidden)
				return
			}
		} else if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
			http.Error(w, "cross-site request blocked", http.StatusForbidden)
			return
		}
		h.ServeHTTP(w, r)
	})
}

func clientIP(r *http.Request) string {
	// Behind Coolify's Traefik the first X-Forwarded-For hop is the client.
	if xf := r.Header.Get("X-Forwarded-For"); xf != "" {
		return strings.TrimSpace(strings.Split(xf, ",")[0])
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func safeNext(n string) string {
	if n == "" || !strings.HasPrefix(n, "/") || strings.HasPrefix(n, "//") || strings.HasPrefix(n, "/\\") || strings.HasPrefix(n, "/login") {
		return "/"
	}
	return n
}

func (s *Server) loginForm(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		if _, err := s.Signer.Verify(c.Value, time.Now()); err == nil {
			http.Redirect(w, r, safeNext(r.URL.Query().Get("next")), http.StatusSeeOther)
			return
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	render(w, r, 0, nil, views.Login("", safeNext(r.URL.Query().Get("next")), "", core.Display()))
}

func (s *Server) loginPost(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if err := r.ParseForm(); err != nil {
		render(w, r, http.StatusBadRequest, nil, views.Login("Could not read the form.", "/", "", core.Display()))
		return
	}
	email := auth.NormalizeEmail(r.FormValue("email"))
	pw := r.FormValue("password")
	next := safeNext(r.FormValue("next"))
	ipKey, emKey := "ip:"+clientIP(r), "em:"+email
	now := time.Now()
	if !s.Limiter.Allowed(ipKey, now) || !s.Limiter.Allowed(emKey, now) {
		render(w, r, http.StatusTooManyRequests, nil, views.Login("Too many attempts. Wait a few minutes and try again.", next, email, core.Display()))
		return
	}
	u, err := s.Store.GetUser(r.Context(), email)
	ok := err == nil && auth.CheckPassword(u.PasswordHash, pw)
	if !ok {
		if err != nil {
			// Spend comparable time when the user does not exist.
			auth.CheckPassword(s.dummyHash, pw)
		}
		s.Limiter.Fail(ipKey, now)
		s.Limiter.Fail(emKey, now)
		s.Log.Warn("login failed", "ip", clientIP(r))
		render(w, r, http.StatusUnauthorized, nil, views.Login("That email and password do not match.", next, email, core.Display()))
		return
	}
	s.Limiter.Reset(ipKey)
	s.Limiter.Reset(emKey)
	s.setSession(w, u.Email)
	s.Log.Info("login", "user", u.Email)
	http.Redirect(w, r, next, http.StatusSeeOther)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	s.clearSession(w)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}
