// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

package session

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestKeyIsKept(t *testing.T) {
	path := filepath.Join(t.TempDir(), "device.key")
	k1, err := LoadOrCreateKey(path)
	if err != nil {
		t.Fatal(err)
	}
	k2, err := LoadOrCreateKey(path)
	if err != nil {
		t.Fatal(err)
	}
	if k1.Fingerprint() == "" || k1.Fingerprint() != k2.Fingerprint() {
		t.Fatalf("fingerprints %q and %q", k1.Fingerprint(), k2.Fingerprint())
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(b, []byte("-----BEGIN PRIVATE KEY-----")) {
		t.Errorf("not PKCS#8 PEM: %q", b[:min(len(b), 40)])
	}
	if runtime.GOOS != "windows" {
		fi, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode().Perm() != 0o600 {
			t.Errorf("mode %v, want 0600", fi.Mode().Perm())
		}
	}
	ents, _ := os.ReadDir(filepath.Dir(path))
	if len(ents) != 1 {
		t.Errorf("files left in the folder: %v", ents)
	}
}

func TestDamagedKeyIsAnError(t *testing.T) {
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(rsaKey)
	if err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string][]byte{
		"garbage": []byte("garbage"),
		"empty":   {},
		"rsa":     pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}),
		"cut":     pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der[:20]}),
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "device.key")
			if err := os.WriteFile(path, content, 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := LoadOrCreateKey(path); err == nil {
				t.Fatal("no error")
			} else if !strings.Contains(err.Error(), path) {
				t.Errorf("error doesn't name the file: %v", err)
			}
			b, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(b, content) {
				t.Error("the file was changed")
			}
		})
	}
}

func TestNoKeyFileInDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a", "b")
	if _, err := LoadOrCreateKey(filepath.Join(dir, "person.key")); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		fi, err := os.Stat(dir)
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode().Perm() != 0o700 {
			t.Errorf("folder mode %v, want 0700", fi.Mode().Perm())
		}
	}
	if _, err := LoadOrCreateKey(dir); err == nil {
		t.Error("a folder as the key: no error")
	}
}

func TestFingerprintForm(t *testing.T) {
	k, err := LoadOrCreateKey(filepath.Join(t.TempDir(), "k"))
	if err != nil {
		t.Fatal(err)
	}
	fp := k.Fingerprint()
	if !strings.HasPrefix(fp, "SHA256:") || len(fp) != len("SHA256:")+43 {
		t.Fatalf("fingerprint %q", fp)
	}
	if got, err := ParseFingerprint(fp); err != nil || got != fp {
		t.Errorf("ParseFingerprint(%q) = %q, %v", fp, got, err)
	}
	cert, err := x509.ParseCertificate(k.Certificate().Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	if FingerprintOf(cert) != fp {
		t.Errorf("FingerprintOf %q, want %q", FingerprintOf(cert), fp)
	}
	if FingerprintOf(nil) != "" {
		t.Error("FingerprintOf(nil)")
	}
	body := fp[len("SHA256:"):]
	for _, bad := range []string{
		"", "SHA256:", "sha256:" + body, "SHA256:" + body + "=", "SHA256:" + body[:42], "SHA256:" + body + "A",
		"SHA256:" + strings.Repeat("!", 43), "MD5:" + body, " " + fp,
	} {
		if _, err := ParseFingerprint(bad); err == nil {
			t.Errorf("ParseFingerprint(%q): no error", bad)
		}
	}
}

func TestCertificateDates(t *testing.T) {
	k, err := LoadOrCreateKey(filepath.Join(t.TempDir(), "k"))
	if err != nil {
		t.Fatal(err)
	}
	c := k.Certificate()
	if len(c.Certificate) != 1 || c.PrivateKey == nil {
		t.Fatalf("certificate %+v", c)
	}
	cert, err := x509.ParseCertificate(c.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	if cert.NotBefore.Year() != 1970 || cert.NotAfter.Year() != 9999 {
		t.Errorf("dates %v to %v", cert.NotBefore, cert.NotAfter)
	}
}

func TestZeroKey(t *testing.T) {
	var k Key
	if k.Fingerprint() != "" || len(k.Certificate().Certificate) != 0 {
		t.Error("a zero Key has a fingerprint or a certificate")
	}
}
