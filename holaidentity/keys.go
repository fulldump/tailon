// Code copied from github.com/fulldump/glue2/holaidentity@5e27855 by holaidentity/sync.sh. DO NOT EDIT.

package holaidentity

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

// GenerateKey creates a new signing key. It returns the private key string
// (keep it secret, configure it in Glue) and the public key string
// (configure it in services).
func GenerateKey() (privateKey, publicKey string, err error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}
	kidBytes := make([]byte, 6)
	if _, err := rand.Read(kidBytes); err != nil {
		return "", "", err
	}
	kid := "k" + time.Now().UTC().Format("20060102") + "-" + hex.EncodeToString(kidBytes)
	privateKey = kid + ":" + base64.StdEncoding.EncodeToString(priv.Seed())
	publicKey = kid + ":" + base64.StdEncoding.EncodeToString(pub)
	return privateKey, publicKey, nil
}

// KeySet is the JSON document Glue publishes with its public keys.
type KeySet struct {
	Keys []PublishedKey `json:"keys"`
}

type PublishedKey struct {
	KeyId     string `json:"kid"`
	Algorithm string `json:"alg"`
	PublicKey string `json:"public_key"` // "<kid>:<base64>"
}

// KeySetHandler serves the public keys of the given verification key strings
// (typically the current and previous Glue keys).
func KeySetHandler(publicKeys ...string) http.HandlerFunc {
	set := KeySet{Keys: []PublishedKey{}}
	for _, k := range publicKeys {
		kid, _, err := splitKey(k)
		if err != nil {
			continue
		}
		set.Keys = append(set.Keys, PublishedKey{KeyId: kid, Algorithm: "Ed25519", PublicKey: k})
	}
	body, _ := json.Marshal(set)
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "public, max-age=300")
		w.Write(body)
	}
}

// FetchKeys downloads a KeySet (e.g. https://glue2.hola.cloud/.well-known/hola-identity-keys)
// and adds its keys to the verifier.
func (v *Verifier) FetchKeys(url string, client *http.Client) error {
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	resp, err := client.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("fetch identity keys: unexpected status %d", resp.StatusCode)
	}
	set := KeySet{}
	if err := json.NewDecoder(resp.Body).Decode(&set); err != nil {
		return err
	}
	for _, k := range set.Keys {
		if err := v.AddKey(k.PublicKey); err != nil {
			return err
		}
	}
	return nil
}
