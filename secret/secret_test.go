package secret

import (
	"bytes"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// vectorKey is the key of the known values: 32 bytes of 0x2a.
var vectorKey = bytes.Repeat([]byte{0x2a}, KeySize)

// TestKnownValue keeps the format identical across the programs that share it.
// Each value was made with vectorKey by another implementation; a change that
// breaks either of them breaks the secrets those programs saved.
func TestKnownValue(t *testing.T) {
	for _, known := range []struct{ source, value, plain string }{
		{"Control Panel 3.x (Go)", "enc:v1:544e62ce:aNUTk0jLUpv+Hpv0kW1av/mRUhSweKagT/nF3PuqMJZaR/b+zz/oTfIYI6zGig==", "OWLCMS test secret"},
		{"Tracker (JavaScript, secret-store.js)", "enc:v1:544e62ce:A4QqLjjs6jrwh3xn52R3MuLatpVZ1yURCA4H6JIaeLKJZ8uhJNNTh27UlQ==", "made by Tracker"},
	} {
		plain, err := Open(vectorKey, known.value)
		if err != nil || plain != known.plain {
			t.Errorf("%s value: Open() = %q, %v; want %q", known.source, plain, err, known.plain)
		}
	}
	if got := Fingerprint(vectorKey); got != "544e62ce" {
		t.Errorf("Fingerprint() = %q, want 544e62ce", got)
	}
}

func TestSealOpenRoundTrip(t *testing.T) {
	first, err := Seal(vectorKey, "s3cret key")
	if err != nil {
		t.Fatal(err)
	}
	second, _ := Seal(vectorKey, "s3cret key")
	if !strings.HasPrefix(first, Prefix+"544e62ce:") || strings.Contains(first, "s3cret") || !IsEncrypted(first) {
		t.Fatalf("Seal() = %q", first)
	}
	if first == second {
		t.Fatal("two encryptions of one value are identical: the nonce is not random")
	}
	for _, value := range []string{first, second, "  " + first + "\n"} {
		if plain, err := Open(vectorKey, value); err != nil || plain != "s3cret key" {
			t.Fatalf("Open(%q) = %q, %v", value, plain, err)
		}
	}
}

func TestOpenRefusesOtherKeysAndDamagedValues(t *testing.T) {
	value, _ := Seal(vectorKey, "s3cret")
	other := bytes.Repeat([]byte{7}, KeySize)
	if _, err := Open(other, value); !errors.Is(err, ErrOtherKey) {
		t.Fatalf("Open() with another key = %v, want ErrOtherKey", err)
	}

	payload := strings.TrimPrefix(value, Prefix)
	fingerprint, encoded, _ := strings.Cut(payload, ":")
	sealed, _ := base64.StdEncoding.DecodeString(encoded)
	sealed[len(sealed)-1] ^= 1
	tampered := Prefix + fingerprint + ":" + base64.StdEncoding.EncodeToString(sealed)
	for _, damaged := range []string{"", "s3cret", Prefix, Prefix + fingerprint, Prefix + fingerprint + ":%%%", Prefix + fingerprint + ":AAAA", tampered} {
		if _, err := Open(vectorKey, damaged); !errors.Is(err, ErrInvalid) {
			t.Errorf("Open(%q) = %v, want ErrInvalid", damaged, err)
		}
	}
	if _, err := Seal([]byte("short"), "x"); err == nil {
		t.Fatal("Seal() accepted a short key")
	}
}

func TestLoadKeyCreatesAPrivateKeyFileOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "owlcms", "test.aes")
	if _, err := LoadKey(path, false); !errors.Is(err, ErrNoKey) {
		t.Fatalf("LoadKey() of a missing key without create = %v, want ErrNoKey", err)
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatal("LoadKey() without create made a key")
	}
	key, err := LoadKey(path, true)
	if err != nil || len(key) != KeySize {
		t.Fatalf("LoadKey(create) = %d bytes, %v", len(key), err)
	}
	again, err := LoadKey(path, true)
	if err != nil || !bytes.Equal(again, key) {
		t.Fatal("a second LoadKey() did not return the same key")
	}
	if runtime.GOOS != "windows" {
		file, _ := os.Stat(path)
		folder, _ := os.Stat(filepath.Dir(path))
		if file.Mode().Perm() != 0o600 || folder.Mode().Perm() != 0o700 {
			t.Fatalf("key file %v and folder %v, want 0600 and 0700", file.Mode().Perm(), folder.Mode().Perm())
		}
	}
	if err := os.WriteFile(path, []byte("not a key\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadKey(path, true); err == nil {
		t.Fatal("LoadKey() accepted a damaged key file")
	}
}

func TestKeyPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	path, err := KeyPath("video-access.aes")
	if err != nil || path != filepath.Join(home, ".owlcms", "video-access.aes") {
		t.Fatalf("KeyPath() = %q, %v", path, err)
	}
	for _, bad := range []string{"", ".hidden", "../escape", "a/b", "a b"} {
		if _, err := KeyPath(bad); err == nil {
			t.Errorf("KeyPath(%q) accepted", bad)
		}
	}
}
