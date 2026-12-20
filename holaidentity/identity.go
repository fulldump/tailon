// Code copied from github.com/fulldump/glue2/holaidentity@45fcd9d by holaidentity/sync.sh. DO NOT EDIT.

// Package holaidentity defines the identity that the hola.cloud gateway (Glue)
// attaches to every request it proxies, and the tools services use to verify
// it.
//
// Glue authenticates the caller once (session cookie, project API key or
// workload token), resolves the tenant project and signs a short-lived token
// with Ed25519. The token travels in the X-Hola-Identity header. Services
// verify it with Glue's public key, so they never implement authentication
// themselves and can not be fooled by forged headers, even when reached
// directly.
//
// The package only depends on the Go standard library.
package holaidentity

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Header is the HTTP header that carries the signed identity token.
const Header = "X-Hola-Identity"

// TokenPrefix identifies the token format version.
const TokenPrefix = "hola1."

// DefaultTTL is the lifetime of tokens issued for proxied requests.
const DefaultTTL = 60 * time.Second

// Kinds of callers.
const (
	KindUser     = "user"     // a human with a session
	KindAPIKey   = "apikey"   // a project API key (apps, CI, agents)
	KindWorkload = "workload" // code running on hola.cloud (lambda, container)
	KindService  = "service"  // a hola.cloud platform service
)

// Well known roles.
const (
	RoleOwner         = "owner"          // owner of the tenant project
	RolePlatformAdmin = "platform-admin" // hola.cloud operator
)

var (
	ErrMalformed   = errors.New("malformed identity token")
	ErrSignature   = errors.New("invalid identity token signature")
	ErrUnknownKey  = errors.New("identity token signed with an unknown key")
	ErrExpired     = errors.New("identity token expired")
	ErrNotYetValid = errors.New("identity token issued in the future")
	ErrAudience    = errors.New("identity token issued for another host")
)

type User struct {
	Id      string `json:"id"`
	Nick    string `json:"nick,omitempty"`
	Email   string `json:"email,omitempty"`
	Picture string `json:"picture,omitempty"`
}

type APIKey struct {
	Id      string `json:"id"`
	Name    string `json:"name,omitempty"`
	OwnerId string `json:"owner_id,omitempty"` // user that created the key
}

type Workload struct {
	Type       string `json:"type"`        // "lambda" | "container"
	ResourceId string `json:"resource_id"` // lambda id, service repository...
}

// Identity is the payload of the signed token.
type Identity struct {
	KeyId  string `json:"kid"`
	Issuer string `json:"iss"`

	Kind    string `json:"kind"`
	Subject string `json:"sub"` // stable id of the caller, unique across kinds

	User     *User     `json:"user,omitempty"`
	APIKey   *APIKey   `json:"api_key,omitempty"`
	Workload *Workload `json:"workload,omitempty"`

	// ProjectId is the tenant project the caller acts on. Glue only sets it
	// after checking the caller may act on it. Empty when the request is
	// not project scoped (e.g. a user listing their projects).
	ProjectId string `json:"project,omitempty"`
	// RouteProjectId is the project that owns the route (host) being called.
	RouteProjectId string `json:"route_project,omitempty"`
	// Audience is the host the token was issued for.
	Audience string `json:"aud,omitempty"`

	Roles []string `json:"roles,omitempty"`

	// RequestId correlates logs across services.
	RequestId string `json:"req,omitempty"`

	IssuedAt  int64 `json:"iat"` // unix seconds
	ExpiresAt int64 `json:"exp"` // unix seconds

	// Legacy is true when the identity was built from the old unsigned
	// X-Glue-Authentication header (migration only). Never serialized.
	Legacy bool `json:"-"`
}

// HasRole reports whether the identity has the role.
func (i *Identity) HasRole(role string) bool {
	if i == nil {
		return false
	}
	for _, r := range i.Roles {
		if r == role {
			return true
		}
	}
	return false
}

// IsPlatformAdmin reports whether the caller is a hola.cloud operator: a
// human session (kind user) that Glue signed with the platform-admin role.
// Glue only adds the role for users in its admins list, and only on requests
// to platform (system) hosts or on its own server-to-server admin calls.
// API keys, workloads, services and legacy (unsigned) identities are never
// platform admins, whatever roles they carry.
func (i *Identity) IsPlatformAdmin() bool {
	return i != nil && !i.Legacy && i.Kind == KindUser && i.User != nil &&
		i.User.Id != "" && i.Subject == i.User.Id && i.HasRole(RolePlatformAdmin)
}

// IsOwner reports whether the caller can fully manage ProjectId. API keys
// and workloads act with owner permissions on their own project.
func (i *Identity) IsOwner() bool {
	return i != nil && i.ProjectId != "" && i.HasRole(RoleOwner)
}

// UserId returns the id of the human behind the call: the user for sessions,
// the creator for API keys. Empty for workloads and services.
func (i *Identity) UserId() string {
	if i == nil {
		return ""
	}
	if i.User != nil {
		return i.User.Id
	}
	if i.APIKey != nil {
		return i.APIKey.OwnerId
	}
	return ""
}

var b64 = base64.RawURLEncoding

// Signer issues identity tokens. Only Glue holds a Signer.
type Signer struct {
	keyId   string
	private ed25519.PrivateKey
	issuer  string
	now     func() time.Time
}

// NewSigner creates a signer from a private key string produced by
// GenerateKey ("<kid>:<base64 seed>").
func NewSigner(privateKey string, issuer string) (*Signer, error) {
	kid, seed, err := splitKey(privateKey)
	if err != nil {
		return nil, err
	}
	if len(seed) != ed25519.SeedSize {
		return nil, fmt.Errorf("private key seed must be %d bytes", ed25519.SeedSize)
	}
	if issuer == "" {
		issuer = "glue"
	}
	return &Signer{
		keyId:   kid,
		private: ed25519.NewKeyFromSeed(seed),
		issuer:  issuer,
		now:     time.Now,
	}, nil
}

// KeyId returns the id of the signing key.
func (s *Signer) KeyId() string { return s.keyId }

// PublicKey returns the public key string ("<kid>:<base64 key>") to configure
// verifiers with.
func (s *Signer) PublicKey() string {
	return s.keyId + ":" + base64.StdEncoding.EncodeToString(s.private.Public().(ed25519.PublicKey))
}

// Sign fills KeyId, Issuer, IssuedAt and ExpiresAt (when zero, using ttl)
// and returns the token.
func (s *Signer) Sign(id Identity, ttl time.Duration) (string, error) {
	if ttl <= 0 {
		ttl = DefaultTTL
	}
	now := s.now()
	id.KeyId = s.keyId
	id.Issuer = s.issuer
	if id.IssuedAt == 0 {
		id.IssuedAt = now.Unix()
	}
	if id.ExpiresAt == 0 {
		id.ExpiresAt = now.Add(ttl).Unix()
	}
	payload, err := json.Marshal(id)
	if err != nil {
		return "", err
	}
	signed := TokenPrefix + b64.EncodeToString(payload)
	sig := ed25519.Sign(s.private, []byte(signed))
	return signed + "." + b64.EncodeToString(sig), nil
}

// Verifier checks identity tokens against a set of public keys. Several keys
// can be active at the same time to rotate Glue's signing key without
// downtime.
type Verifier struct {
	keys   map[string]ed25519.PublicKey
	leeway time.Duration
	now    func() time.Time

	// AllowLegacy accepts the old unsigned X-Glue-Authentication header when
	// no X-Hola-Identity is present. Only for the migration period, and only
	// when the service is not reachable except through Glue.
	AllowLegacy bool

	// Audiences, when set, are the hosts this service is served at (e.g.
	// "inceptiondb.hola.cloud", "*.lambdas.hola.cloud"). Tokens Glue signed
	// for any other host are rejected, so a backend receiving visitors'
	// tokens (a customer app, a container) can not replay them against this
	// service. Configure it in every service (HOLA_IDENTITY_AUDIENCE).
	Audiences []string
}

// AudienceAllowed reports whether aud matches one of the configured
// audiences (exact, or "*.<suffix>" for subdomains). With no audiences
// configured every audience is allowed.
func (v *Verifier) AudienceAllowed(aud string) bool {
	if len(v.Audiences) == 0 {
		return true
	}
	aud = strings.ToLower(strings.TrimSpace(aud))
	if aud == "" {
		return false
	}
	for _, a := range v.Audiences {
		a = strings.ToLower(strings.TrimSpace(a))
		if a == aud {
			return true
		}
		if strings.HasPrefix(a, "*.") && strings.HasSuffix(aud, a[1:]) && len(aud) > len(a)-1 {
			return true
		}
	}
	return false
}

// NewVerifier creates a verifier from public key strings
// ("<kid>:<base64 key>").
func NewVerifier(publicKeys ...string) (*Verifier, error) {
	v := &Verifier{
		keys:   map[string]ed25519.PublicKey{},
		leeway: 30 * time.Second,
		now:    time.Now,
	}
	for _, k := range publicKeys {
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		if err := v.AddKey(k); err != nil {
			return nil, err
		}
	}
	return v, nil
}

// AddKey adds a public key ("<kid>:<base64 key>").
func (v *Verifier) AddKey(publicKey string) error {
	kid, raw, err := splitKey(publicKey)
	if err != nil {
		return err
	}
	if len(raw) != ed25519.PublicKeySize {
		return fmt.Errorf("public key must be %d bytes", ed25519.PublicKeySize)
	}
	v.keys[kid] = ed25519.PublicKey(raw)
	return nil
}

// HasKeys reports whether at least one key is configured.
func (v *Verifier) HasKeys() bool { return v != nil && len(v.keys) > 0 }

// Verify checks the signature and validity window and returns the identity.
func (v *Verifier) Verify(token string) (*Identity, error) {
	if !strings.HasPrefix(token, TokenPrefix) {
		return nil, ErrMalformed
	}
	dot := strings.LastIndexByte(token, '.')
	if dot <= len(TokenPrefix) {
		return nil, ErrMalformed
	}
	signed, sigPart := token[:dot], token[dot+1:]
	payload, err := b64.DecodeString(signed[len(TokenPrefix):])
	if err != nil {
		return nil, ErrMalformed
	}
	sig, err := b64.DecodeString(sigPart)
	if err != nil {
		return nil, ErrMalformed
	}
	id := &Identity{}
	if err := json.Unmarshal(payload, id); err != nil {
		return nil, ErrMalformed
	}
	key, ok := v.keys[id.KeyId]
	if !ok {
		return nil, ErrUnknownKey
	}
	if !ed25519.Verify(key, []byte(signed), sig) {
		return nil, ErrSignature
	}
	now := v.now()
	if now.Add(-v.leeway).Unix() > id.ExpiresAt {
		return nil, ErrExpired
	}
	if now.Add(v.leeway).Unix() < id.IssuedAt {
		return nil, ErrNotYetValid
	}
	if !v.AudienceAllowed(id.Audience) {
		return nil, ErrAudience
	}
	return id, nil
}

func splitKey(s string) (kid string, raw []byte, err error) {
	parts := strings.SplitN(strings.TrimSpace(s), ":", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", nil, errors.New(`key must have the form "<kid>:<base64>"`)
	}
	raw, err = base64.StdEncoding.DecodeString(parts[1])
	if err != nil {
		raw, err = base64.RawStdEncoding.DecodeString(parts[1])
	}
	if err != nil {
		return "", nil, fmt.Errorf("invalid base64 key: %w", err)
	}
	return parts[0], raw, nil
}
