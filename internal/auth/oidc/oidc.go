// SPDX-License-Identifier: AGPL-3.0-only

// Package oidc signs users in through an OpenID Connect provider with the
// authorization-code flow, PKCE, state and nonce (US-DBS1.2.2).
package oidc

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	coreoidc "github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

// Errors Complete returns; every one turns into a 400 without a session (AC2).
var (
	ErrState    = errors.New("oidc: unknown or expired state")
	ErrNonce    = errors.New("oidc: id_token nonce does not match")
	ErrExchange = errors.New("oidc: code exchange failed")
	ErrToken    = errors.New("oidc: id_token is not valid")
)

// Params is what the server's config gives the provider.
type Params struct {
	Issuer         string
	ClientID       string
	ClientSecret   string
	RedirectURL    string
	AllowedDomains []string // email domains that may get a new account; empty allows none
}

// Claims is what a verified id_token says about the user.
type Claims struct {
	Subject       string
	Email         string
	EmailVerified bool
}

type pending struct {
	nonce    string
	verifier string
	expires  time.Time
}

// Provider is one configured OpenID Connect provider.
type Provider struct {
	oauth    *oauth2.Config
	verifier *coreoidc.IDTokenVerifier
	allowed  map[string]bool

	mu      sync.Mutex
	pending map[string]pending
	now     func() time.Time
	ttl     time.Duration
}

// New discovers the provider and holds the login settings. It fails when the
// issuer's discovery document cannot be read.
func New(ctx context.Context, p Params) (*Provider, error) {
	discovered, err := coreoidc.NewProvider(ctx, p.Issuer)
	if err != nil {
		return nil, fmt.Errorf("oidc: cannot read discovery for OIDC_ISSUER %s: %w", p.Issuer, err)
	}
	allowed := make(map[string]bool, len(p.AllowedDomains))
	for _, d := range p.AllowedDomains {
		if d = strings.ToLower(strings.TrimSpace(d)); d != "" {
			allowed[d] = true
		}
	}
	return &Provider{
		oauth: &oauth2.Config{
			ClientID:     p.ClientID,
			ClientSecret: p.ClientSecret,
			Endpoint:     discovered.Endpoint(),
			RedirectURL:  p.RedirectURL,
			Scopes:       []string{coreoidc.ScopeOpenID, "email", "profile"},
		},
		verifier: discovered.Verifier(&coreoidc.Config{ClientID: p.ClientID}),
		allowed:  allowed,
		pending:  map[string]pending{},
		now:      time.Now,
		ttl:      10 * time.Minute,
	}, nil
}

// Begin starts a login: it returns the state to keep in the browser cookie
// and the provider URL carrying state, nonce and the PKCE challenge.
func (p *Provider) Begin() (state, authURL string, err error) {
	state, err = randomToken()
	if err != nil {
		return "", "", err
	}
	nonce, err := randomToken()
	if err != nil {
		return "", "", err
	}
	verifier := oauth2.GenerateVerifier()
	now := p.now()
	p.mu.Lock()
	for s, pend := range p.pending {
		if !now.Before(pend.expires) {
			delete(p.pending, s)
		}
	}
	p.pending[state] = pending{nonce: nonce, verifier: verifier, expires: now.Add(p.ttl)}
	p.mu.Unlock()
	authURL = p.oauth.AuthCodeURL(state,
		coreoidc.Nonce(nonce),
		oauth2.S256ChallengeOption(verifier),
		oauth2.AccessTypeOnline,
	)
	return state, authURL, nil
}

// Complete exchanges the code and verifies the id_token's signature, issuer,
// audience, expiry and nonce. state is single-use and must come from Begin.
func (p *Provider) Complete(ctx context.Context, state, code string) (Claims, error) {
	if state == "" || code == "" {
		return Claims{}, ErrState
	}
	p.mu.Lock()
	pend, ok := p.pending[state]
	delete(p.pending, state)
	p.mu.Unlock()
	if !ok || !p.now().Before(pend.expires) {
		return Claims{}, ErrState
	}

	tok, err := p.oauth.Exchange(ctx, code, oauth2.VerifierOption(pend.verifier))
	if err != nil {
		return Claims{}, fmt.Errorf("%w: %v", ErrExchange, err)
	}
	rawID, _ := tok.Extra("id_token").(string)
	if rawID == "" {
		return Claims{}, fmt.Errorf("%w: the token response has no id_token", ErrToken)
	}
	idToken, err := p.verifier.Verify(ctx, rawID)
	if err != nil {
		return Claims{}, fmt.Errorf("%w: %v", ErrToken, err)
	}

	var raw map[string]json.RawMessage
	if err := idToken.Claims(&raw); err != nil {
		return Claims{}, fmt.Errorf("%w: %v", ErrToken, err)
	}
	var nonce string
	_ = json.Unmarshal(raw["nonce"], &nonce)
	if subtle.ConstantTimeCompare([]byte(nonce), []byte(pend.nonce)) != 1 {
		return Claims{}, ErrNonce
	}

	c := Claims{Subject: idToken.Subject}
	_ = json.Unmarshal(raw["email"], &c.Email)
	_ = json.Unmarshal(raw["email_verified"], &c.EmailVerified)
	return c, nil
}

// DomainAllowed reports whether a new account may be created for email's
// domain (OIDC_ALLOWED_DOMAINS).
func (p *Provider) DomainAllowed(email string) bool {
	at := strings.LastIndexByte(email, '@')
	if at < 0 || at == len(email)-1 {
		return false
	}
	return p.allowed[strings.ToLower(email[at+1:])]
}

// claimStrings reads a claim that should be a list of names; some providers
// send one name as a plain string.
func randomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
