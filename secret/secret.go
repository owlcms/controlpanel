// Package secret encrypts the secrets that OWLCMS programs save in their
// configuration files, so that a copied or shared configuration does not reveal
// them.
//
// A value is encrypted with AES-256-GCM under a 32-byte key kept in a file of
// its own under ~/.owlcms, outside the folders that hold the configurations. An
// encrypted value reads
//
//	enc:v1:<key fingerprint>:<base64 of nonce, ciphertext and tag>
//
// where the fingerprint is the first 4 bytes of the SHA-256 of the key, in hex,
// and the nonce is the standard 12 bytes. A key file holds the base64 of the key
// on one line. The same format is read and written by the Control Panel, Video,
// Tracker and OWLCMS, which keep it identical: see TestKnownValue.
//
// This package has an identical copy in each Go program that uses it: secret/
// in the Control Panel and internal/secret/ in Video. Change both copies
// together; comparing the two folders must show no difference.
package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Prefix starts every encrypted value.
const Prefix = "enc:v1:"

// KeySize is the size of a key, in bytes.
const KeySize = 32

var (
	// ErrNoKey means the key file does not exist and was not to be created.
	ErrNoKey = errors.New("secret: key file not found")
	// ErrOtherKey means the value was encrypted with another key, for instance
	// on another computer.
	ErrOtherKey = errors.New("secret: value encrypted with another key")
	// ErrInvalid means the value is not a well-formed encrypted value, or does
	// not decrypt.
	ErrInvalid = errors.New("secret: invalid encrypted value")
)

var keyNamePattern = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9._-]*$`)

// KeyDir is ~/.owlcms, the folder holding the key files.
func KeyDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("locating home directory: %w", err)
	}
	return filepath.Join(home, ".owlcms"), nil
}

// KeyPath is ~/.owlcms/<name>. A name uses letters, digits, '.', '_' or '-',
// and does not start with '.'.
func KeyPath(name string) (string, error) {
	if !keyNamePattern.MatchString(name) {
		return "", fmt.Errorf("invalid key name %q: use letters, digits, '.', '_' or '-', not starting with '.'", name)
	}
	dir, err := KeyDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, name), nil
}

// LoadKey reads the key in path. When the file does not exist, it is created
// with a new random key if create is true, readable by its owner only in a
// folder only its owner can enter; otherwise LoadKey returns ErrNoKey.
func LoadKey(path string, create bool) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err == nil {
		key, decodeErr := base64.StdEncoding.DecodeString(strings.TrimSpace(string(data)))
		if decodeErr != nil || len(key) != KeySize {
			return nil, fmt.Errorf("invalid encryption key in %s", path)
		}
		return key, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("reading encryption key %s: %w", path, err)
	}
	if !create {
		return nil, fmt.Errorf("%w: %s", ErrNoKey, path)
	}

	key := make([]byte, KeySize)
	if _, err := rand.Read(key); err != nil {
		return nil, fmt.Errorf("generating encryption key: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("creating encryption key folder %s: %w", filepath.Dir(path), err)
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, fmt.Errorf("creating encryption key %s: %w", path, err)
	}
	defer file.Close()
	if _, err := file.WriteString(base64.StdEncoding.EncodeToString(key) + "\n"); err != nil {
		return nil, fmt.Errorf("writing encryption key %s: %w", path, err)
	}
	return key, nil
}

// Fingerprint identifies a key in the values it encrypted.
func Fingerprint(key []byte) string {
	sum := sha256.Sum256(key)
	return hex.EncodeToString(sum[:4])
}

// IsEncrypted reports whether value has the form of an encrypted value.
func IsEncrypted(value string) bool {
	return strings.HasPrefix(strings.TrimSpace(value), Prefix)
}

func newGCM(key []byte) (cipher.AEAD, error) {
	if len(key) != KeySize {
		return nil, fmt.Errorf("secret: key of %d bytes, want %d", len(key), KeySize)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// Seal encrypts plain with key. Each call uses a new random nonce, so the same
// plain text gives a different value every time.
func Seal(key []byte, plain string) (string, error) {
	gcm, err := newGCM(key)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", fmt.Errorf("generating nonce: %w", err)
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plain), nil)
	return Prefix + Fingerprint(key) + ":" + base64.StdEncoding.EncodeToString(sealed), nil
}

// Open decrypts a value made by Seal. It fails with ErrOtherKey when the value
// was encrypted with another key, and ErrInvalid when it is malformed or
// altered.
func Open(key []byte, value string) (string, error) {
	payload, ok := strings.CutPrefix(strings.TrimSpace(value), Prefix)
	if !ok {
		return "", ErrInvalid
	}
	fingerprint, encoded, ok := strings.Cut(payload, ":")
	if !ok {
		return "", ErrInvalid
	}
	gcm, err := newGCM(key)
	if err != nil {
		return "", err
	}
	if fingerprint != Fingerprint(key) {
		return "", ErrOtherKey
	}
	sealed, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(sealed) < gcm.NonceSize() {
		return "", ErrInvalid
	}
	plain, err := gcm.Open(nil, sealed[:gcm.NonceSize()], sealed[gcm.NonceSize():], nil)
	if err != nil {
		return "", ErrInvalid
	}
	return string(plain), nil
}
