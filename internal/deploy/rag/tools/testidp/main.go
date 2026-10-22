// Command testidp is a minimal, standards-shaped OIDC provider (an "IdP") used
// only by internal/deploy/rag/tools/contract-sso.ps1 to exercise NexAdmin's
// third-party OIDC *client* login chain end to end on a single machine.
//
// It is deliberately NOT a product IdP: it auto-approves authorization (no login
// page), keeps authorization codes in memory, and signs id_tokens with an
// ephemeral RSA key that is persisted to a temp dir so restarts reuse it. It is
// a real protocol counterpart though: discovery, authorization-code endpoint,
// token endpoint (RS256 id_token in exchange for the code), JWKS and PKCE (S256)
// are all implemented for real. Standard library only, no extra dependencies.
//
// Modes (-mode, or GET /__control?mode= to flip at runtime):
//
//	normal  sign id_tokens with the key advertised by JWKS (happy path)
//	broken  sign with a DIFFERENT key while still advertising the real one,
//	        so the client must reject the id_token signature
//	expired emit an already-expired id_token so the client must reject exp
//	down    the token endpoint answers 503 (provider failure during exchange)
package main

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"flag"
	"log"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type conf struct {
	Addr         string
	ClientID     string
	ClientSecret string
	Redirect     string
	Sub          string
	Email        string
	Name         string
	Issuer       string
	Mode         string
	KeyDir       string
	kid          string
}

type authCode struct {
	nonce     string
	redirect  string
	challenge string
	method    string
	exp       time.Time
}

type idp struct {
	c            conf
	key          *rsa.PrivateKey
	badKey       *rsa.PrivateKey
	mu           sync.Mutex
	modeOverride string
	codes        map[string]authCode
	tokens       map[string]map[string]any
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func randToken(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return b64(b)
}

func keyID(pub *rsa.PublicKey) string {
	der, _ := x509.MarshalPKIXPublicKey(pub)
	sum := sha256.Sum256(der)
	return b64(sum[:])[:16]
}

func loadOrCreateKey(dir string) (*rsa.PrivateKey, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	p := filepath.Join(dir, "id_rsa.pem")
	if raw, err := os.ReadFile(p); err == nil {
		if blk, _ := pem.Decode(raw); blk != nil {
			if k, err := x509.ParsePKCS1PrivateKey(blk.Bytes); err == nil {
				return k, nil
			}
			if k8, err := x509.ParsePKCS8PrivateKey(blk.Bytes); err == nil {
				if rk, ok := k8.(*rsa.PrivateKey); ok {
					return rk, nil
				}
			}
		}
	}
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, err
	}
	blk := &pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(k)}
	_ = os.WriteFile(p, pem.EncodeToMemory(blk), 0o600)
	return k, nil
}

func (s *idp) sign(key *rsa.PrivateKey, claims map[string]any) (string, error) {
	h := map[string]any{"alg": "RS256", "typ": "JWT", "kid": s.c.kid}
	hb, _ := json.Marshal(h)
	cb, _ := json.Marshal(claims)
	input := b64(hb) + "." + b64(cb)
	sum := sha256.Sum256([]byte(input))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		return "", err
	}
	return input + "." + b64(sig), nil
}

func pkceChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return b64(sum[:])
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, code, desc string) {
	writeJSON(w, status, map[string]any{"error": code, "error_description": desc})
}

func (s *idp) discovery(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"issuer":                                s.c.Issuer,
		"authorization_endpoint":                s.c.Issuer + "/authorize",
		"token_endpoint":                        s.c.Issuer + "/token",
		"jwks_uri":                              s.c.Issuer + "/jwks",
		"userinfo_endpoint":                     s.c.Issuer + "/userinfo",
		"response_types_supported":              []string{"code"},
		"grant_types_supported":                 []string{"authorization_code"},
		"subject_types_supported":               []string{"public"},
		"id_token_signing_alg_values_supported": []string{"RS256"},
		"scopes_supported":                      []string{"openid", "email", "profile"},
	})
}

func (s *idp) jwks(w http.ResponseWriter, r *http.Request) {
	pub := s.key.Public().(*rsa.PublicKey)
	writeJSON(w, http.StatusOK, map[string]any{"keys": []any{map[string]any{
		"kty": "RSA", "use": "sig", "alg": "RS256", "kid": s.c.kid,
		"n": b64(pub.N.Bytes()), "e": b64(big.NewInt(int64(pub.E)).Bytes()),
	}}})
}

func (s *idp) authorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if q.Get("client_id") != s.c.ClientID {
		writeErr(w, http.StatusBadRequest, "invalid_request", "unknown client_id")
		return
	}
	redirect := q.Get("redirect_uri")
	if redirect != s.c.Redirect {
		writeErr(w, http.StatusBadRequest, "invalid_request", "redirect_uri not registered")
		return
	}
	code := randToken(24)
	s.mu.Lock()
	s.codes[code] = authCode{
		nonce: q.Get("nonce"), redirect: redirect,
		challenge: q.Get("code_challenge"), method: q.Get("code_challenge_method"),
		exp: time.Now().Add(5 * time.Minute),
	}
	s.mu.Unlock()
	loc := redirect
	sep := "?"
	if strings.Contains(loc, "?") {
		sep = "&"
	}
	loc += sep + "code=" + url.QueryEscape(code) + "&state=" + url.QueryEscape(q.Get("state"))
	http.Redirect(w, r, loc, http.StatusFound)
}

func (s *idp) token(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "invalid_request", "POST required")
		return
	}
	mode := s.currentMode()
	if mode == "down" {
		writeErr(w, http.StatusServiceUnavailable, "temporarily_unavailable", "provider temporarily unavailable")
		return
	}
	_ = r.ParseForm()
	if r.Form.Get("grant_type") != "authorization_code" {
		writeErr(w, http.StatusBadRequest, "unsupported_grant_type", "only authorization_code")
		return
	}
	if r.Form.Get("client_id") != s.c.ClientID || r.Form.Get("client_secret") != s.c.ClientSecret {
		writeErr(w, http.StatusUnauthorized, "invalid_client", "bad client credentials")
		return
	}
	code := r.Form.Get("code")
	s.mu.Lock()
	rec, ok := s.codes[code]
	delete(s.codes, code)
	s.mu.Unlock()
	if !ok || time.Now().After(rec.exp) {
		writeErr(w, http.StatusBadRequest, "invalid_grant", "unknown or expired code")
		return
	}
	if r.Form.Get("redirect_uri") != rec.redirect {
		writeErr(w, http.StatusBadRequest, "invalid_grant", "redirect_uri mismatch")
		return
	}
	if rec.challenge != "" {
		if rec.method != "S256" || pkceChallenge(r.Form.Get("code_verifier")) != rec.challenge {
			writeErr(w, http.StatusBadRequest, "invalid_grant", "PKCE verification failed")
			return
		}
	}
	now := time.Now()
	exp := now.Add(5 * time.Minute)
	if mode == "expired" {
		exp = now.Add(-1 * time.Hour)
	}
	claims := map[string]any{
		"iss": s.c.Issuer, "sub": s.c.Sub, "aud": s.c.ClientID,
		"exp": exp.Unix(), "iat": now.Unix(), "nonce": rec.nonce,
		"name": s.c.Name, "email": s.c.Email, "email_verified": true,
		"preferred_username": s.c.Sub,
	}
	key := s.key
	if mode == "broken" {
		key = s.badKey
	}
	idToken, err := s.sign(key, claims)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "server_error", "sign failed")
		return
	}
	access := randToken(32)
	s.mu.Lock()
	s.tokens[access] = claims
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"access_token": access, "id_token": idToken, "token_type": "Bearer",
		"expires_in": 300, "scope": "openid email profile",
	})
}

func (s *idp) userinfo(w http.ResponseWriter, r *http.Request) {
	tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	s.mu.Lock()
	claims, ok := s.tokens[tok]
	s.mu.Unlock()
	if !ok {
		writeErr(w, http.StatusUnauthorized, "invalid_token", "unknown access token")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"sub": claims["sub"], "name": claims["name"], "email": claims["email"], "email_verified": true,
	})
}

// currentMode returns the active token-signing behaviour: the -mode flag unless
// overridden at runtime via /__control (used by contract-sso.ps1 so it never has
// to restart this process on a fixed port).
func (s *idp) currentMode() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.modeOverride != "" {
		return s.modeOverride
	}
	return s.c.Mode
}

// control GET /__control?mode=normal|broken|expired|down flips the runtime mode and
// echoes the now-active one. Non-OIDC test-only side channel.
func (s *idp) control(w http.ResponseWriter, r *http.Request) {
	m := r.URL.Query().Get("mode")
	s.mu.Lock()
	if m != "" {
		s.modeOverride = m
	}
	cur := s.modeOverride
	s.mu.Unlock()
	if cur == "" {
		cur = s.c.Mode
	}
	writeJSON(w, http.StatusOK, map[string]any{"mode": cur})
}

func main() {
	var c conf
	flag.StringVar(&c.Addr, "addr", "127.0.0.1:19095", "listen address")
	flag.StringVar(&c.ClientID, "client-id", "nexrag-testidp", "expected client_id")
	flag.StringVar(&c.ClientSecret, "client-secret", "nexrag-testidp-secret", "expected client_secret")
	flag.StringVar(&c.Redirect, "redirect", "http://127.0.0.1:18080/login/oauth/oidc", "registered redirect_uri")
	flag.StringVar(&c.Sub, "sub", "testuser", "subject (sub) to assert")
	flag.StringVar(&c.Email, "email", "", "email claim (default: sub, or sub@testidp.local)")
	flag.StringVar(&c.Name, "name", "Test User", "name claim")
	flag.StringVar(&c.Issuer, "issuer", "", "issuer URL (default http://<addr>)")
	flag.StringVar(&c.Mode, "mode", "normal", "normal | broken | expired")
	flag.StringVar(&c.KeyDir, "keydir", "", "signing key dir (default <temp>/nexrag-testidp-keys)")
	flag.Parse()
	if c.Issuer == "" {
		c.Issuer = "http://" + c.Addr
	}
	c.Issuer = strings.TrimRight(c.Issuer, "/")
	if c.Email == "" {
		if strings.Contains(c.Sub, "@") {
			c.Email = c.Sub
		} else {
			c.Email = c.Sub + "@testidp.local"
		}
	}
	if c.KeyDir == "" {
		c.KeyDir = filepath.Join(os.TempDir(), "nexrag-testidp-keys")
	}
	key, err := loadOrCreateKey(c.KeyDir)
	if err != nil {
		log.Fatalf("testidp: key: %v", err)
	}
	s := &idp{c: c, key: key, codes: map[string]authCode{}, tokens: map[string]map[string]any{}}
	s.c.kid = keyID(&key.PublicKey)
	bad, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		log.Fatalf("testidp: bad key: %v", err)
	}
	s.badKey = bad
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", s.discovery)
	mux.HandleFunc("/jwks", s.jwks)
	mux.HandleFunc("/authorize", s.authorize)
	mux.HandleFunc("/token", s.token)
	mux.HandleFunc("/userinfo", s.userinfo)
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.HandleFunc("/__control", s.control)
	log.Printf("testidp: issuer=%s client_id=%s mode=%s kid=%s listen=%s", c.Issuer, c.ClientID, c.Mode, s.c.kid, c.Addr)
	srv := &http.Server{Addr: c.Addr, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	if err := srv.ListenAndServe(); err != nil {
		log.Fatalf("testidp: %v", err)
	}
}
