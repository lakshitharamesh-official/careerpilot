package linkedin

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

const callback = "/api/v1/auth/linkedin/callback"
const issuer = "https://www.linkedin.com/oauth"

type Identity struct {
	Subject       string
	Name          string
	Email         string
	EmailVerified bool
}

type Client struct {
	config oauth2.Config
	verify *oidc.IDTokenVerifier
	http   *http.Client
	origin string
}

func New(id, secret, redirect, publicOrigin string) (*Client, error) {
	if id == "" && secret == "" && redirect == "" {
		return nil, nil
	}
	u, err := url.Parse(redirect)
	if err != nil || id == "" || secret == "" || u.User != nil || u.Hostname() == "" ||
		u.Path != callback || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("configure LINKEDIN_CLIENT_ID, LINKEDIN_CLIENT_SECRET, and LINKEDIN_REDIRECT_URL ending in " + callback)
	}
	origin := u.Scheme + "://" + u.Host
	localhost := u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1"
	if (publicOrigin != "" && origin != publicOrigin) ||
		(publicOrigin == "" && !(u.Scheme == "http" && localhost)) {
		return nil, errors.New("LINKEDIN_REDIRECT_URL must use PUBLIC_ORIGIN or a loopback HTTP origin for local development")
	}
	client := &http.Client{
		Timeout:       12 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	keys := oidc.NewRemoteKeySet(oidc.ClientContext(context.Background(), client), "https://www.linkedin.com/oauth/openid/jwks")
	return &Client{
		config: oauth2.Config{
			ClientID: id, ClientSecret: secret, RedirectURL: redirect,
			Scopes: []string{oidc.ScopeOpenID, "profile", "email"},
			Endpoint: oauth2.Endpoint{
				AuthURL: "https://www.linkedin.com/oauth/v2/authorization", TokenURL: "https://www.linkedin.com/oauth/v2/accessToken",
				AuthStyle: oauth2.AuthStyleInParams,
			},
		},
		verify: oidc.NewVerifier(issuer, keys, &oidc.Config{ClientID: id, SupportedSigningAlgs: []string{oidc.RS256}}),
		http:   client, origin: origin,
	}, nil
}

func (c *Client) Origin() string { return c.origin }

func (c *Client) AuthURL(state, nonce, verifier string) string {
	return c.config.AuthCodeURL(state, oidc.Nonce(nonce), oauth2.S256ChallengeOption(verifier))
}

func (c *Client) Exchange(ctx context.Context, code, nonce, verifier string) (Identity, error) {
	ctx = oidc.ClientContext(ctx, c.http)
	token, err := c.config.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		var rejected *oauth2.RetrieveError
		if errors.As(err, &rejected) && rejected.Response != nil {
			reason := rejected.ErrorCode
			switch reason {
			case "invalid_client", "invalid_grant", "invalid_request", "unauthorized_client", "invalid_scope":
			default:
				reason = "provider_rejected"
			}
			slog.Warn("LinkedIn token exchange failed", "http_status", rejected.Response.StatusCode, "reason", reason)
		} else {
			slog.Warn("LinkedIn token exchange failed", "reason", "transport_or_unreadable_response")
		}
		return Identity{}, errors.New("LinkedIn code exchange failed")
	}
	raw, ok := token.Extra("id_token").(string)
	if !ok {
		slog.Warn("LinkedIn ID token rejected", "reason", "missing_id_token")
		return Identity{}, errors.New("LinkedIn did not return an ID token")
	}
	verified, err := c.verify.Verify(ctx, raw)
	if err != nil {
		reason := "verification_failed"
		if strings.Contains(err.Error(), "issued by a different provider") {
			reason = "issuer_mismatch"
		}
		slog.Warn("LinkedIn ID token rejected", "reason", reason)
		return Identity{}, errors.New("LinkedIn ID token was invalid")
	}
	if verified.Nonce != nonce {
		slog.Warn("LinkedIn ID token rejected", "reason", "nonce_mismatch", "nonce_present", verified.Nonce != "")
		return Identity{}, errors.New("LinkedIn ID token nonce was invalid")
	}
	if verified.Subject == "" || len(verified.Subject) > 512 {
		slog.Warn("LinkedIn ID token rejected", "reason", "invalid_subject")
		return Identity{}, errors.New("LinkedIn ID token subject was invalid")
	}

	var claims struct {
		Name            string `json:"name"`
		Email           string `json:"email"`
		EmailVerified   bool   `json:"email_verified"`
		AuthorizedParty string `json:"azp"`
	}
	if verified.Claims(&claims) != nil ||
		(claims.AuthorizedParty != "" && claims.AuthorizedParty != c.config.ClientID) ||
		(len(verified.Audience) > 1 && claims.AuthorizedParty == "") {
		slog.Warn("LinkedIn ID token rejected", "reason", "invalid_claims")
		return Identity{}, errors.New("LinkedIn ID token claims were invalid")
	}
	return Identity{Subject: verified.Subject, Name: strings.TrimSpace(claims.Name), Email: claims.Email, EmailVerified: claims.EmailVerified}, nil
}
