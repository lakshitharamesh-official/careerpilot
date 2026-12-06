package auth

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/mail"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"careerpilot/internal/platform/linkedin"
	"golang.org/x/oauth2"
)

const linkedinCookie = "careerpilot_linkedin_flow"
const linkedinFlowLifetime = 10 * time.Minute

var (
	errEmailConflict   = errors.New("LinkedIn email already registered")
	errUnverifiedEmail = errors.New("LinkedIn email unavailable or unverified")
)

type linkedinProvider interface {
	Origin() string
	AuthURL(state, nonce, verifier string) string
	Exchange(context.Context, string, string, string) (linkedin.Identity, error)
}

func (h *Handler) RegisterLinkedIn(mux *http.ServeMux, provider linkedinProvider) {
	mux.HandleFunc("GET /api/v1/auth/linkedin/status", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]bool{"enabled": provider != nil})
	})
	mux.HandleFunc("GET /api/v1/profile/linkedin", h.RequireSession(h.linkedinStatus))
	mux.HandleFunc("DELETE /api/v1/profile/linkedin", h.RequireSessionMutation(h.disconnectLinkedIn))
	mux.HandleFunc("POST /api/v1/profile/linkedin/password", h.RequireSessionMutation(h.setInitialPassword))
	if provider == nil {
		return
	}
	mux.HandleFunc("POST /api/v1/auth/linkedin/start", h.mutation(func(w http.ResponseWriter, r *http.Request) {
		h.startLinkedIn(w, r, provider, nil)
	}))
	mux.HandleFunc("POST /api/v1/profile/linkedin/connect", h.RequireSessionMutation(func(w http.ResponseWriter, r *http.Request, owner string) {
		h.startLinkedIn(w, r, provider, &owner)
	}))
	mux.HandleFunc("GET /api/v1/auth/linkedin/callback", func(w http.ResponseWriter, r *http.Request) {
		h.finishLinkedIn(w, r, provider)
	})
}

func (h *Handler) startLinkedIn(w http.ResponseWriter, r *http.Request, provider linkedinProvider, owner *string) {
	// Cookies and callback must use the same browser-facing origin.
	if origin := r.Header.Get("Origin"); origin != "" && origin != provider.Origin() {
		writeError(w, http.StatusForbidden, "invalid_origin", "Open CareerPilot on the configured LinkedIn redirect origin.")
		return
	}
	state, browser := oauth2.GenerateVerifier(), oauth2.GenerateVerifier()
	nonce, verifier := oauth2.GenerateVerifier(), oauth2.GenerateVerifier()
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	if _, err := h.db.ExecContext(ctx, `
		WITH expired AS (DELETE FROM linkedin_oauth_flows WHERE expires_at <= now())
		INSERT INTO linkedin_oauth_flows (state_hash, browser_hash, nonce, verifier, owner_id, expires_at)
		VALUES ($1,$2,$3,$4,$5,$6)`, sessionHash(state), sessionHash(browser), nonce, verifier, owner,
		time.Now().Add(linkedinFlowLifetime)); err != nil {
		unavailable(w)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: linkedinCookie, Value: browser, Path: "/api/v1/auth/linkedin/callback",
		MaxAge: int(linkedinFlowLifetime.Seconds()), HttpOnly: true,
		Secure: h.publicOrigin != "", SameSite: http.SameSiteLaxMode,
	})
	writeJSON(w, http.StatusOK, map[string]string{"url": provider.AuthURL(state, nonce, verifier)})
}

func (h *Handler) finishLinkedIn(w http.ResponseWriter, r *http.Request, provider linkedinProvider) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	callback := r.URL.Query()
	state := callback.Get("state")
	cookie, cookieErr := r.Cookie(linkedinCookie)
	http.SetCookie(w, &http.Cookie{Name: linkedinCookie, Path: "/api/v1/auth/linkedin/callback",
		MaxAge: -1, HttpOnly: true, Secure: h.publicOrigin != "", SameSite: http.SameSiteLaxMode})
	redirect := func(status, page string) {
		http.Redirect(w, r, provider.Origin()+"/?linkedin="+url.QueryEscape(status)+"#"+page, http.StatusSeeOther)
	}
	if cookieErr != nil || len(cookie.Value) != 43 || len(state) != 43 {
		redirect("invalid_flow", "overview")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	var nonce, verifier string
	var owner *string
	err := h.db.QueryRowContext(ctx, `
		DELETE FROM linkedin_oauth_flows
		WHERE state_hash = $1 AND browser_hash = $2 AND expires_at > now()
		RETURNING nonce, verifier, owner_id`, sessionHash(state), sessionHash(cookie.Value)).
		Scan(&nonce, &verifier, &owner)
	if err != nil {
		redirect("invalid_flow", "overview")
		return
	}
	page := "overview"
	if owner != nil {
		page = "settings"
	}
	if code := callback.Get("error"); code != "" || callback.Get("code") == "" {
		status := "authorization_failed"
		switch code {
		case "unauthorized_scope_error", "invalid_scope", "insufficient_scope":
			status = "scope_missing"
		case "user_cancelled_login", "user_cancelled_authorize", "access_denied":
			status = "cancelled"
		}
		slog.Warn("LinkedIn authorization stopped", "reason", status)
		redirect(status, page)
		return
	}
	identity, err := provider.Exchange(ctx, callback.Get("code"), nonce, verifier)
	if err != nil {
		redirect("provider_error", page)
		return
	}
	if owner != nil {
		var linked string
		token := sessionToken(r)
		err = h.db.QueryRowContext(ctx, `
			INSERT INTO linkedin_accounts (user_id, subject, display_name)
			SELECT user_id, $2, NULLIF($3,'') FROM sessions
			WHERE token_hash = $1 AND user_id = $4 AND expires_at > now()
			ON CONFLICT (user_id) DO UPDATE SET display_name = EXCLUDED.display_name
			WHERE linkedin_accounts.subject = EXCLUDED.subject
			RETURNING subject`, sessionHash(token), identity.Subject, identity.Name, *owner).Scan(&linked)
		if err != nil {
			redirect("could_not_connect", page)
			return
		}
		redirect("connected", page)
		return
	}
	s, err := h.signInLinkedIn(ctx, identity)
	switch {
	case errors.Is(err, errEmailConflict):
		redirect("email_exists", page)
	case errors.Is(err, errUnverifiedEmail):
		redirect("email_required", page)
	case err != nil:
		redirect("provider_error", page)
	default:
		h.setCookie(w, s.token, s.expires, int(sessionLifetime.Seconds()))
		redirect("signed_in", page)
	}
}

func (h *Handler) signInLinkedIn(ctx context.Context, identity linkedin.Identity) (session, error) {
	tx, err := h.db.BeginTx(ctx, nil)
	if err != nil {
		return session{}, err
	}
	defer tx.Rollback()
	// Serialize simultaneous registrations for the same provider subject.
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))", "linkedin:"+identity.Subject); err != nil {
		return session{}, err
	}
	var id string
	err = tx.QueryRowContext(ctx, "SELECT user_id FROM linkedin_accounts WHERE subject = $1", identity.Subject).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		email := strings.ToLower(strings.TrimSpace(identity.Email))
		address, parseErr := mail.ParseAddress(email)
		if !identity.EmailVerified || parseErr != nil || address.Address != email || len(email) > 254 {
			return session{}, errUnverifiedEmail
		}
		err = tx.QueryRowContext(ctx, "INSERT INTO users (email) VALUES ($1) ON CONFLICT (email) DO NOTHING RETURNING id", email).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return session{}, errEmailConflict
		}
		if err != nil {
			return session{}, err
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO candidate_profiles (user_id) VALUES ($1)", id); err != nil {
			return session{}, err
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO linkedin_accounts (user_id, subject, display_name) VALUES ($1,$2,NULLIF($3,''))",
			id, identity.Subject, identity.Name); err != nil {
			return session{}, err
		}
	} else if err != nil {
		return session{}, err
	}
	s, err := newSession()
	if err != nil {
		return session{}, err
	}
	if err = saveSession(ctx, tx, id, s); err != nil {
		return session{}, err
	}
	return s, tx.Commit()
}

func (h *Handler) linkedinStatus(w http.ResponseWriter, r *http.Request, owner string) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	var connected, canDisconnect bool
	var name string
	err := h.db.QueryRowContext(ctx, `
		SELECT l.user_id IS NOT NULL, COALESCE(l.display_name,''), u.password_hash IS NOT NULL
		FROM users u LEFT JOIN linkedin_accounts l ON l.user_id = u.id WHERE u.id = $1`, owner).
		Scan(&connected, &name, &canDisconnect)
	if err != nil {
		unavailable(w)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"connected": connected, "name": name, "canDisconnect": canDisconnect})
}

func (h *Handler) disconnectLinkedIn(w http.ResponseWriter, r *http.Request, owner string) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	res, err := h.db.ExecContext(ctx, `
		DELETE FROM linkedin_accounts l USING users u
		WHERE l.user_id = $1 AND u.id = l.user_id AND u.password_hash IS NOT NULL`, owner)
	if err != nil {
		unavailable(w)
		return
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		writeError(w, http.StatusConflict, "cannot_disconnect", "A password sign-in is required before disconnecting LinkedIn.")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) setInitialPassword(w http.ResponseWriter, r *http.Request, owner string) {
	var input struct {
		Password string `json:"password"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || !errors.Is(decoder.Decode(new(json.RawMessage)), io.EOF) ||
		utf8.RuneCountInString(input.Password) < 12 || len(input.Password) > 1024 {
		writeError(w, http.StatusUnprocessableEntity, "invalid_password", "Use a password of at least 12 characters and at most 1024 bytes.")
		return
	}
	if !h.reservePasswordWork(w) {
		return
	}
	defer func() { <-h.passwordWork }()
	hash, err := hashPassword(input.Password)
	if err != nil {
		unavailable(w)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	var id string
	err = h.db.QueryRowContext(ctx, `
		UPDATE users SET password_hash = $3 WHERE id = $1 AND password_hash IS NULL
		AND EXISTS (SELECT FROM sessions WHERE token_hash = $2 AND user_id = $1
			AND created_at > now() - interval '10 minutes' AND expires_at > now())
		RETURNING id`, owner, sessionHash(sessionToken(r)), hash).Scan(&id)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		writeError(w, http.StatusConflict, "fresh_session_required", "Sign in with LinkedIn again to set a password, or use your existing password.")
	case err != nil:
		unavailable(w)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
