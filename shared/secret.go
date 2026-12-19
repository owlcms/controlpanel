package shared

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"controlpanel/secret"
)

// ErrSecretReentryRequired means a saved secret cannot be used on this installation and must be typed again.
var ErrSecretReentryRequired = errors.New("the saved key must be entered again")

// installationKeyName is the control panel's own key in ~/.owlcms. It is outside the install folder so copying that
// folder does not carry the key.
const installationKeyName = "controlpanel.aes"

// installationKeyPath returns ~/.owlcms/controlpanel.aes, after moving there a key left by an earlier control panel:
// ~/.owlcms/key (3.8.1 to 3.9.x), or the file ~/.owlcms itself (3.8.0). The key is unchanged, so saved secrets stay
// readable.
func installationKeyPath() (string, error) {
	folder, err := secret.KeyDir()
	if err != nil {
		return "", err
	}
	keyPath := filepath.Join(folder, installationKeyName)
	if err := migrateInstallationKey(folder, keyPath); err != nil {
		return "", err
	}
	return keyPath, nil
}

func migrateInstallationKey(folder, keyPath string) error {
	if info, err := os.Stat(folder); err == nil && info.Mode().IsRegular() {
		// 3.8.0: the file ~/.owlcms is the key. Move it aside first, so it is never lost, then into the new folder.
		aside := folder + ".key-migration"
		if err := os.Rename(folder, aside); err != nil {
			return fmt.Errorf("moving legacy encryption key %s: %w", folder, err)
		}
		if err := os.MkdirAll(folder, 0o700); err != nil {
			_ = os.Rename(aside, folder)
			return fmt.Errorf("creating encryption key folder %s: %w", folder, err)
		}
		if err := os.Rename(aside, keyPath); err != nil {
			return fmt.Errorf("moving legacy encryption key to %s: %w", keyPath, err)
		}
		return nil
	}
	if _, err := os.Stat(keyPath); err == nil {
		return nil
	}
	oldPath := filepath.Join(folder, "key")
	if _, err := os.Stat(oldPath); err == nil {
		if err := os.Rename(oldPath, keyPath); err != nil {
			return fmt.Errorf("renaming encryption key %s to %s: %w", oldPath, keyPath, err)
		}
	}
	return nil
}

func loadInstallationKey(create bool) ([]byte, error) {
	keyPath, err := installationKeyPath()
	if err != nil {
		return nil, err
	}
	return secret.LoadKey(keyPath, create)
}

// NamedKeyPath returns ~/.owlcms/<keyName>, for a key file kept apart from the control panel's own installation key.
func NamedKeyPath(keyName string) (string, error) {
	if keyName == "key" || keyName == installationKeyName {
		return "", fmt.Errorf("invalid key name %q: use letters, digits, '.', '_' or '-', not starting with '.', and not %q or \"key\"", keyName, installationKeyName)
	}
	path, err := secret.KeyPath(keyName)
	if err != nil {
		return "", fmt.Errorf("invalid key name %q: use letters, digits, '.', '_' or '-', not starting with '.', and not %q or \"key\"", keyName, installationKeyName)
	}
	return path, nil
}

// EncryptSecretWithNamedKey encrypts plain with the key in ~/.owlcms/<keyName>, creating it on first use.
// The program that decrypts the value reads the same file, for example OWLCMS with apiprotection.aes.
func EncryptSecretWithNamedKey(keyName, plain string) (string, error) {
	keyPath, err := NamedKeyPath(keyName)
	if err != nil {
		return "", err
	}
	plain = strings.TrimSpace(plain)
	if plain == "" {
		return "", nil
	}
	key, err := secret.LoadKey(keyPath, true)
	if err != nil {
		return "", err
	}
	return secret.Seal(key, plain)
}

// IsSecretSet reports whether a saved key property holds a key: an empty key is saved as an empty value, never encrypted.
func IsSecretSet(value string) bool {
	return strings.TrimSpace(value) != ""
}

// EncryptSecret encrypts plain with the installation key, creating ~/.owlcms/controlpanel.aes on first use.
// A blank key yields an empty value.
func EncryptSecret(plain string) (string, error) {
	plain = strings.TrimSpace(plain)
	if plain == "" {
		return "", nil
	}
	key, err := loadInstallationKey(true)
	if err != nil {
		return "", err
	}
	return secret.Seal(key, plain)
}

// DecryptSecret returns values without the encryption prefix unchanged, so hand-edited plain values still work.
func DecryptSecret(value string) (string, error) {
	if !IsSecretSet(value) {
		return "", nil
	}
	if !secret.IsEncrypted(value) {
		return value, nil
	}
	key, err := loadInstallationKey(false)
	if errors.Is(err, secret.ErrNoKey) {
		return "", fmt.Errorf("%w: it was encrypted on another computer or the installation key was removed", ErrSecretReentryRequired)
	}
	if err != nil {
		return "", err
	}
	plain, err := secret.Open(key, value)
	switch {
	case errors.Is(err, secret.ErrOtherKey):
		return "", fmt.Errorf("%w: it was encrypted on another computer", ErrSecretReentryRequired)
	case err != nil:
		return "", fmt.Errorf("%w: the saved value is invalid", ErrSecretReentryRequired)
	}
	return plain, nil
}
