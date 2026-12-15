package auth

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"testing"
)

func TestHashVerify(t *testing.T) {
	h, err := Hash("motdepasse123")
	if err != nil {
		t.Fatal(err)
	}
	if !Verify(h, "motdepasse123") {
		t.Fatal("le mot de passe doit être accepté")
	}
	if Verify(h, "mauvais") {
		t.Fatal("un mauvais mot de passe doit être refusé")
	}
	if Verify("plain", "plain") {
		t.Fatal("un hash non salé doit être refusé")
	}
	if NeedsRehash(h) {
		t.Fatal("un hash courant ne doit pas être réhashé")
	}
	if _, err := Hash(""); err == nil {
		t.Fatal("un mot de passe vide doit être refusé")
	}
}

func TestNeedsRehash(t *testing.T) {
	if !NeedsRehash("sha256$aa$bb") {
		t.Fatal("un hash legacy doit être marqué pour rehash")
	}
	if !NeedsRehash("pbkdf2-sha256$1000$aa$bb") {
		t.Fatal("un nombre d'itérations trop faible doit être réhashé")
	}
	if !NeedsRehash("") {
		t.Fatal("un hash vide doit être réhashé")
	}
}

func TestLegacyVerify(t *testing.T) {
	salt := []byte{0x00, 0x11, 0x22, 0x33, 0x44, 0x55, 0x66, 0x77,
		0x88, 0x99, 0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff}
	sum := sha256.Sum256(append(append([]byte(nil), salt...), []byte("secret123")...))
	legacy := fmt.Sprintf("sha256$%s$%s", hex.EncodeToString(salt), hex.EncodeToString(sum[:]))
	if !Verify(legacy, "secret123") {
		t.Fatal("le hash legacy valide doit être accepté")
	}
	if Verify(legacy, "mauvais") {
		t.Fatal("le hash legacy doit refuser un mauvais mot de passe")
	}
}
