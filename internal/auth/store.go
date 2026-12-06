package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"time"
)

const sessionLifetime = 7 * 24 * time.Hour

type user struct {
	ID    string `json:"id"`
	Email string `json:"email"`
}

type session struct {
	token   string
	expires time.Time
}

func newSession() (session, error) {
	token := make([]byte, 32)
	if _, err := rand.Read(token); err != nil {
		return session{}, err
	}
	return session{base64.RawURLEncoding.EncodeToString(token), time.Now().Add(sessionLifetime)}, nil
}

func sessionHash(token string) []byte {
	hash := sha256.Sum256([]byte(token))
	return hash[:]
}

type sessionWriter interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func saveSession(ctx context.Context, db sessionWriter, userID string, s session) error {
	_, err := db.ExecContext(ctx,
		"INSERT INTO sessions (token_hash, user_id, expires_at) VALUES ($1, $2, $3)",
		sessionHash(s.token), userID, s.expires)
	return err
}

func (h *Handler) createAccount(ctx context.Context, email, hash string, s session) (user, error) {
	tx, err := h.db.BeginTx(ctx, nil)
	if err != nil {
		return user{}, err
	}
	defer tx.Rollback()

	var u user
	err = tx.QueryRowContext(ctx, `
		INSERT INTO users (email, password_hash) VALUES ($1, $2)
		ON CONFLICT (email) DO NOTHING RETURNING id, email`, email, hash).Scan(&u.ID, &u.Email)
	if err != nil {
		return user{}, err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO candidate_profiles (user_id) VALUES ($1)", u.ID); err != nil {
		return user{}, err
	}
	if err := saveSession(ctx, tx, u.ID, s); err != nil {
		return user{}, err
	}
	return u, tx.Commit()
}
