// SPDX-License-Identifier: GPL-3.0-or-later

package backup

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
)

// Encryption of the backups with OpenPGP (task 22.2, docs/backups.md#encryption).

// maxKeys limits the keys of one upload or keyserver answer.
const maxKeys = 20

// Keyring is the OpenPGP keyring of dcdash: the public keys the backups can be
// encrypted to. It is an armored key file below the data directory.
type Keyring struct {
	path string

	mu   sync.Mutex
	keys openpgp.EntityList
}

// KeyInfo describes a public key.
type KeyInfo struct {
	// Fingerprint is the fingerprint of the primary key, upper-case hex.
	Fingerprint string `json:"fingerprint"`
	// KeyID is the long key ID (the last 16 hex digits of a v4 fingerprint).
	KeyID     string     `json:"keyId"`
	UserIDs   []string   `json:"userIds"`
	Algorithm string     `json:"algorithm"`
	Bits      int        `json:"bits,omitempty"`
	Created   time.Time  `json:"created"`
	Expires   *time.Time `json:"expires,omitempty"`
	Revoked   bool       `json:"revoked"`
	Expired   bool       `json:"expired"`
	// CanEncrypt is true if the key has a valid encryption (sub)key now.
	CanEncrypt bool `json:"canEncrypt"`
}

// ErrKeyNotFound reports a fingerprint that isn't in the keyring.
var ErrKeyNotFound = errors.New("key not in the keyring")

// OpenKeyring reads the keyring in path; a missing file is an empty keyring.
func OpenKeyring(path string) (*Keyring, error) {
	k := &Keyring{path: path}
	data, err := os.ReadFile(path) //nolint:gosec // G304: the path comes from the data directory
	switch {
	case errors.Is(err, os.ErrNotExist):
		return k, nil
	case err != nil:
		return nil, fmt.Errorf("backup: keyring: %w", err)
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return k, nil
	}
	if k.keys, err = openpgp.ReadArmoredKeyRing(bytes.NewReader(data)); err != nil {
		return nil, fmt.Errorf("backup: keyring %s: %w", path, err)
	}
	return k, nil
}

// Fingerprint returns the fingerprint of a key in upper-case hex.
func Fingerprint(e *openpgp.Entity) string {
	return strings.ToUpper(hex.EncodeToString(e.PrimaryKey.Fingerprint))
}

// ParseKeys reads public keys, armored or binary. Private keys are refused: the
// keyring only needs public keys, and private ones must not end up on the server.
func ParseKeys(data []byte) (openpgp.EntityList, error) {
	var (
		list openpgp.EntityList
		err  error
	)
	if bytes.Contains(data, []byte("-----BEGIN PGP")) {
		list, err = readArmored(data)
	} else {
		list, err = openpgp.ReadKeyRing(bytes.NewReader(data))
	}
	if err != nil {
		return nil, fmt.Errorf("not an OpenPGP public key: %w", err)
	}
	if len(list) == 0 {
		return nil, errors.New("no OpenPGP key found")
	}
	if len(list) > maxKeys {
		return nil, fmt.Errorf("more than %d keys", maxKeys)
	}
	for _, e := range list {
		if e.PrivateKey != nil {
			return nil, errors.New("the file contains a private key; add only public keys")
		}
	}
	return list, nil
}

// readArmored reads all armored key blocks of data (a file may have several).
func readArmored(data []byte) (openpgp.EntityList, error) {
	var list openpgp.EntityList
	for {
		i := bytes.Index(data, []byte("-----BEGIN PGP"))
		if i < 0 {
			return list, nil
		}
		data = data[i:]
		block, err := armor.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		if block.Type == openpgp.PrivateKeyType {
			return nil, errors.New("the file contains a private key; add only public keys")
		}
		if block.Type != openpgp.PublicKeyType {
			return nil, fmt.Errorf("an armored %q, not a public key", block.Type)
		}
		keys, err := openpgp.ReadKeyRing(block.Body)
		if err != nil {
			return nil, err
		}
		list = append(list, keys...)
		end := bytes.Index(data, []byte("-----END PGP"))
		if end < 0 {
			return list, nil
		}
		data = data[end+len("-----END PGP"):]
	}
}

// Info describes a key at the time now.
func Info(e *openpgp.Entity, now time.Time) KeyInfo {
	pk := e.PrimaryKey
	in := KeyInfo{Fingerprint: Fingerprint(e), KeyID: strings.ToUpper(pk.KeyIdString()), Algorithm: algorithm(pk.PubKeyAlgo),
		Created: pk.CreationTime.UTC(), Revoked: e.Revoked(now), UserIDs: []string{}}
	if bits, err := pk.BitLength(); err == nil && rsaLike(pk.PubKeyAlgo) {
		in.Bits = int(bits)
	}
	for _, id := range e.Identities {
		in.UserIDs = append(in.UserIDs, id.Name)
	}
	slices.Sort(in.UserIDs)
	if sig, _ := e.PrimarySelfSignature(); sig != nil && sig.KeyLifetimeSecs != nil && *sig.KeyLifetimeSecs > 0 {
		t := pk.CreationTime.Add(time.Duration(*sig.KeyLifetimeSecs) * time.Second).UTC()
		in.Expires, in.Expired = &t, now.After(t)
	}
	_, in.CanEncrypt = e.EncryptionKey(now)
	return in
}

func rsaLike(a packet.PublicKeyAlgorithm) bool {
	switch a {
	case packet.PubKeyAlgoRSA, packet.PubKeyAlgoRSAEncryptOnly, packet.PubKeyAlgoRSASignOnly, packet.PubKeyAlgoDSA, packet.PubKeyAlgoElGamal:
		return true
	}
	return false
}

func algorithm(a packet.PublicKeyAlgorithm) string {
	switch a {
	case packet.PubKeyAlgoRSA, packet.PubKeyAlgoRSAEncryptOnly, packet.PubKeyAlgoRSASignOnly:
		return "RSA"
	case packet.PubKeyAlgoDSA:
		return "DSA"
	case packet.PubKeyAlgoElGamal:
		return "ElGamal"
	case packet.PubKeyAlgoECDSA:
		return "ECDSA"
	case packet.PubKeyAlgoECDH:
		return "ECDH"
	case packet.PubKeyAlgoEdDSA:
		return "EdDSA"
	case packet.PubKeyAlgoX25519:
		return "X25519"
	case packet.PubKeyAlgoX448:
		return "X448"
	case packet.PubKeyAlgoEd25519:
		return "Ed25519"
	case packet.PubKeyAlgoEd448:
		return "Ed448"
	}
	return fmt.Sprintf("algorithm %d", a)
}

// List describes the keys of the keyring, sorted by their first user ID.
func (k *Keyring) List() []KeyInfo {
	k.mu.Lock()
	defer k.mu.Unlock()
	now := time.Now()
	out := make([]KeyInfo, 0, len(k.keys))
	for _, e := range k.keys {
		out = append(out, Info(e, now))
	}
	slices.SortFunc(out, func(a, b KeyInfo) int {
		return strings.Compare(strings.ToLower(first(a.UserIDs)+a.Fingerprint), strings.ToLower(first(b.UserIDs)+b.Fingerprint))
	})
	return out
}

func first(s []string) string {
	if len(s) == 0 {
		return ""
	}
	return s[0]
}

// Add adds keys to the keyring; a key that is already there is replaced (for
// example with a new expiry date or a revocation). It returns the keys and
// whether each one replaced a key.
func (k *Keyring) Add(list openpgp.EntityList) ([]KeyInfo, []bool, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	keys := slices.Clone(k.keys)
	now := time.Now()
	infos := make([]KeyInfo, 0, len(list))
	replaced := make([]bool, 0, len(list))
	for _, e := range list {
		fp := Fingerprint(e)
		i := slices.IndexFunc(keys, func(x *openpgp.Entity) bool { return Fingerprint(x) == fp })
		if i >= 0 {
			keys[i] = e
		} else {
			keys = append(keys, e)
		}
		infos = append(infos, Info(e, now))
		replaced = append(replaced, i >= 0)
	}
	if err := k.save(keys); err != nil {
		return nil, nil, err
	}
	k.keys = keys
	return infos, replaced, nil
}

// Delete removes a key; ErrKeyNotFound if it isn't there.
func (k *Keyring) Delete(fingerprint string) (KeyInfo, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	i := slices.IndexFunc(k.keys, func(x *openpgp.Entity) bool { return Fingerprint(x) == fingerprint })
	if i < 0 {
		return KeyInfo{}, ErrKeyNotFound
	}
	info := Info(k.keys[i], time.Now())
	keys := slices.Delete(slices.Clone(k.keys), i, i+1)
	if err := k.save(keys); err != nil {
		return KeyInfo{}, err
	}
	k.keys = keys
	return info, nil
}

// save writes the keys to the keyring file, atomically.
func (k *Keyring) save(keys openpgp.EntityList) error {
	var buf bytes.Buffer
	if len(keys) > 0 {
		w, err := armor.Encode(&buf, openpgp.PublicKeyType, map[string]string{"Comment": "dcdash backup keyring"})
		if err != nil {
			return err
		}
		for _, e := range keys {
			if err := e.Serialize(w); err != nil {
				return fmt.Errorf("backup: keyring: %w", err)
			}
		}
		if err := w.Close(); err != nil {
			return err
		}
		buf.WriteByte('\n')
	}
	if err := os.MkdirAll(filepath.Dir(k.path), 0o700); err != nil {
		return fmt.Errorf("backup: keyring: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(k.path), ".keyring-*")
	if err != nil {
		return fmt.Errorf("backup: keyring: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(buf.Bytes()); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("backup: keyring: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("backup: keyring: %w", err)
	}
	if err := os.Rename(tmp.Name(), k.path); err != nil {
		return fmt.Errorf("backup: keyring: %w", err)
	}
	return nil
}

// RecipientError explains why a configured recipient can't be used.
type RecipientError struct {
	Fingerprint string
	Reason      string
}

func (e *RecipientError) Error() string {
	return "OpenPGP key " + e.Fingerprint + ": " + e.Reason
}

// Recipients returns the keys for the fingerprints, and a text that changes when
// the encryption keys change (the IDs of the encryption subkeys). A fingerprint
// that is missing, revoked, expired or has no encryption key is an error.
func (k *Keyring) Recipients(fingerprints []string, now time.Time) ([]*openpgp.Entity, string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	out := make([]*openpgp.Entity, 0, len(fingerprints))
	ids := make([]string, 0, len(fingerprints))
	for _, fp := range fingerprints {
		i := slices.IndexFunc(k.keys, func(x *openpgp.Entity) bool { return Fingerprint(x) == fp })
		if i < 0 {
			return nil, "", &RecipientError{fp, "not in the keyring of dcdash"}
		}
		e := k.keys[i]
		info := Info(e, now)
		switch {
		case info.Revoked:
			return nil, "", &RecipientError{fp, "revoked"}
		case info.Expired:
			return nil, "", &RecipientError{fp, "expired"}
		}
		key, ok := e.EncryptionKey(now)
		if !ok {
			return nil, "", &RecipientError{fp, "has no valid encryption key"}
		}
		out = append(out, e)
		ids = append(ids, fp+"/"+key.PublicKey.KeyIdString())
	}
	slices.Sort(ids)
	return out, strings.Join(ids, ","), nil
}

// Status returns why a fingerprint can't be used now: "" if it can, else
// "missing", "revoked", "expired" or "noEncryption".
func (k *Keyring) Status(fingerprint string, now time.Time) string {
	_, _, err := k.Recipients([]string{fingerprint}, now)
	var re *RecipientError
	if !errors.As(err, &re) {
		return ""
	}
	switch re.Reason {
	case "revoked":
		return "revoked"
	case "expired":
		return "expired"
	case "has no valid encryption key":
		return "noEncryption"
	}
	return "missing"
}

// encrypt encrypts data to the recipients, ASCII armored.
func encrypt(data []byte, name string, to []*openpgp.Entity) ([]byte, error) {
	var buf bytes.Buffer
	aw, err := armor.Encode(&buf, "PGP MESSAGE", nil)
	if err != nil {
		return nil, err
	}
	pw, err := openpgp.Encrypt(aw, to, nil, &openpgp.FileHints{IsBinary: true, FileName: name}, nil)
	if err != nil {
		return nil, fmt.Errorf("backup: encrypt %s: %w", name, err)
	}
	if _, err := io.Copy(pw, bytes.NewReader(data)); err != nil {
		return nil, err
	}
	if err := pw.Close(); err != nil {
		return nil, err
	}
	if err := aw.Close(); err != nil {
		return nil, err
	}
	buf.WriteByte('\n')
	return buf.Bytes(), nil
}

// plainHash identifies the plain text of a backup and the keys it was encrypted
// to, so that an unchanged configuration isn't encrypted (and committed) again.
func plainHash(keys string, data []byte) string {
	h := sha256.New()
	h.Write([]byte(keys))
	h.Write([]byte{0})
	h.Write(data)
	return hex.EncodeToString(h.Sum(nil))
}
