package auth

import "testing"

func TestEncryptDecryptString(t *testing.T) {
	key := DeriveKey("test-secret-key-for-xhs-tokens")
	plain := "token-2d22cd3c1b55bc7-e83e919a3504b398"

	enc1, err := EncryptString(plain, key)
	if err != nil {
		t.Fatalf("EncryptString failed: %v", err)
	}
	enc2, err := EncryptString(plain, key)
	if err != nil {
		t.Fatalf("EncryptString second call failed: %v", err)
	}
	if enc1 == plain || enc1 == enc2 {
		t.Fatalf("expected randomized ciphertext different from plaintext and previous ciphertext")
	}

	got, err := DecryptString(enc1, key)
	if err != nil {
		t.Fatalf("DecryptString failed: %v", err)
	}
	if got != plain {
		t.Fatalf("DecryptString = %q, want %q", got, plain)
	}

	wrongKey := DeriveKey("wrong-secret")
	if _, err := DecryptString(enc1, wrongKey); err == nil {
		t.Fatal("expected DecryptString with wrong key to fail")
	}
}
