package auth

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"
)

const cookieName = "careerpilot_session"

type Handler struct {
	db           *sql.DB
	publicOrigin string
	dummyHash    string
	passwordWork chan struct{}
}

func New(db *sql.DB, publicOrigin string) (*Handler, error) {
	dummyHash, err := hashPassword("unused credential")
	if err != nil {
		return nil, err
	}
	return &Handler{db: db, publicOrigin: publicOrigin, dummyHash: dummyHash, passwordWork: make(chan struct{}, 4)}, nil
}

func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/auth/register", h.mutation(h.register))
	mux.HandleFunc("POST /api/v1/auth/login", h.mutation(h.login))
	mux.HandleFunc("POST /api/v1/auth/logout", h.mutation(h.logout))
	mux.HandleFunc("GET /api/v1/me", h.withUser(func(w http.ResponseWriter, r *http.Request, u user) {
		writeJSON(w, http.StatusOK, map[string]user{"user": u})
	}))
}

func (h *Handler) mutation(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		expected := h.publicOrigin
		if expected == "" {
			expected = "http://" + r.Host
		}
		origin := r.Header.Get("Origin")
		if r.Header.Get("Sec-Fetch-Site") == "cross-site" ||
			(origin != "" && origin != expected) {
			writeError(w, http.StatusForbidden, "invalid_origin", "Request origin is forbidden.")
			return
		}
		next(w, r)
	}
}

type credentials struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func readCredentials(w http.ResponseWriter, r *http.Request) (credentials, bool) {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "Send credentials as JSON.")
		return credentials{}, false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	var input credentials
	err = decoder.Decode(&input)
	if err == nil {
		var extra json.RawMessage
		err = decoder.Decode(&extra)
		if err == nil {
			err = errors.New("extra JSON value")
		} else if errors.Is(err, io.EOF) {
			err = nil
		}
	}
	if err != nil {
		var limit *http.MaxBytesError
		if errors.As(err, &limit) {
			writeError(w, http.StatusRequestEntityTooLarge, "body_too_large", "Request body is too large.")
		} else {
			writeError(w, http.StatusBadRequest, "invalid_json", "Send one JSON object with email and password.")
		}
		return credentials{}, false
	}
	input.Email = strings.ToLower(strings.TrimSpace(input.Email))
	address, err := mail.ParseAddress(input.Email)
	if err != nil || address.Address != input.Email || len(input.Email) > 254 ||
		utf8.RuneCountInString(input.Password) < 12 || len(input.Password) > 1024 {
		writeError(w, http.StatusUnprocessableEntity, "invalid_credentials_input",
			"Enter a valid email and a password of at least 12 characters and at most 1024 bytes.")
		return credentials{}, false
	}
	return input, true
}

func (h *Handler) reservePasswordWork(w http.ResponseWriter) bool {
	select {
	case h.passwordWork <- struct{}{}:
		return true
	default:
		w.Header().Set("Retry-After", "1")
		writeError(w, http.StatusTooManyRequests, "auth_busy", "Try again in a moment.")
		return false
	}
}

func (h *Handler) register(w http.ResponseWriter, r *http.Request) {
	input, ok := readCredentials(w, r)
	if !ok || !h.reservePasswordWork(w) {
		return
	}
	defer func() { <-h.passwordWork }()
	hash, err := hashPassword(input.Password)
	if err != nil {
		unavailable(w)
		return
	}
	s, err := newSession()
	if err != nil {
		unavailable(w)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	u, err := h.createAccount(ctx, input.Email, hash, s)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusConflict, "email_in_use", "An account already uses this email.")
		return
	}
	if err != nil {
		unavailable(w)
		return
	}
	h.setCookie(w, s.token, s.expires, int(sessionLifetime.Seconds()))
	writeJSON(w, http.StatusCreated, map[string]user{"user": u})
}

func (h *Handler) login(w http.ResponseWriter, r *http.Request) {
	input, ok := readCredentials(w, r)
	if !ok || !h.reservePasswordWork(w) {
		return
	}
	defer func() { <-h.passwordWork }()
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	var u user
	var hash string
	err := h.db.QueryRowContext(ctx, "SELECT id, email, COALESCE(password_hash, '') FROM users WHERE email = $1", input.Email).
		Scan(&u.ID, &u.Email, &hash)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		unavailable(w)
		return
	}
	hasPassword := err == nil && hash != ""
	if !hasPassword {
		hash = h.dummyHash
	}
	if !passwordMatches(input.Password, hash) || !hasPassword {
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "Email or password is incorrect.")
		return
	}
	s, err := newSession()
	if err != nil || saveSession(ctx, h.db, u.ID, s) != nil {
		unavailable(w)
		return
	}
	h.setCookie(w, s.token, s.expires, int(sessionLifetime.Seconds()))
	writeJSON(w, http.StatusOK, map[string]user{"user": u})
}

func sessionToken(r *http.Request) string {
	cookie, err := r.Cookie(cookieName)
	if err != nil || len(cookie.Value) != 43 {
		return ""
	}
	return cookie.Value
}

// RequireSession resolves the authenticated owner before calling a private handler.
func (h *Handler) RequireSession(next func(http.ResponseWriter, *http.Request, string)) http.HandlerFunc {
	return h.withUser(func(w http.ResponseWriter, r *http.Request, u user) {
		next(w, r, u.ID)
	})
}

// RequireSessionMutation also checks the origin of browser requests.
func (h *Handler) RequireSessionMutation(next func(http.ResponseWriter, *http.Request, string)) http.HandlerFunc {
	return h.mutation(h.RequireSession(next))
}

func (h *Handler) withUser(next func(http.ResponseWriter, *http.Request, user)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := sessionToken(r)
		if token == "" {
			writeError(w, http.StatusUnauthorized, "unauthenticated", "Sign in to continue.")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		var u user
		err := h.db.QueryRowContext(ctx, `
			SELECT users.id, users.email FROM sessions
			JOIN users ON users.id = sessions.user_id
			WHERE token_hash = $1 AND expires_at > now()`, sessionHash(token)).Scan(&u.ID, &u.Email)
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusUnauthorized, "unauthenticated", "Sign in to continue.")
			return
		}
		if err != nil {
			unavailable(w)
			return
		}
		next(w, r, u)
	}
}

func (h *Handler) logout(w http.ResponseWriter, r *http.Request) {
	if token := sessionToken(r); token != "" {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		if _, err := h.db.ExecContext(ctx, "DELETE FROM sessions WHERE token_hash = $1", sessionHash(token)); err != nil {
			unavailable(w)
			return
		}
	}
	h.setCookie(w, "", time.Unix(0, 0).UTC(), -1)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) setCookie(w http.ResponseWriter, token string, expires time.Time, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: token, Path: "/api/v1",
		Expires: expires, MaxAge: maxAge, HttpOnly: true,
		Secure: h.publicOrigin != "", SameSite: http.SameSiteLaxMode,
	})
}

func unavailable(w http.ResponseWriter) {
	writeError(w, http.StatusServiceUnavailable, "auth_unavailable", "Authentication is temporarily unavailable.")
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
