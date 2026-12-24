package seal

import (
	"errors"
	"strings"
	"testing"
)

const (
	keyA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	keyB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

func TestSealAndOpen(t *testing.T) {
	b, err := New(keyA)
	if err != nil {
		t.Fatal(err)
	}
	s, err := b.Seal("EAAG-token", "fz_cloud/x/access_token")
	if err != nil {
		t.Fatal(err)
	}
	if !IsSealed(s) || strings.Contains(s, "EAAG") {
		t.Fatalf("not sealed: %q", s)
	}
	again, _ := b.Seal("EAAG-token", "fz_cloud/x/access_token")
	if again == s {
		t.Fatal("two seals of the same value are equal: the nonce is not random")
	}
	plain, stale, err := b.Open(s, "fz_cloud/x/access_token")
	if err != nil || plain != "EAAG-token" || stale {
		t.Fatalf("open = %q, %v, %v", plain, stale, err)
	}
}

func TestOpenRefusesAnotherPlace(t *testing.T) {
	b, _ := New(keyA)
	s, _ := b.Seal("secret", "fz_cloud/x/app_secret")
	for _, where := range []string{"fz_cloud/y/app_secret", "fz_cloud/x/access_token"} {
		if _, _, err := b.Open(s, where); !errors.Is(err, ErrOpen) {
			t.Errorf("opened at %s: %v", where, err)
		}
	}
}

func TestOpenPlainValueIsStale(t *testing.T) {
	b, _ := New(keyA)
	plain, stale, err := b.Open("EAAG-old", "w")
	if err != nil || plain != "EAAG-old" || !stale {
		t.Fatalf("open = %q, %v, %v", plain, stale, err)
	}
	if plain, stale, err := b.Open("", "w"); err != nil || plain != "" || stale {
		t.Fatalf("empty: %q, %v, %v", plain, stale, err)
	}
	if s, _ := b.Seal("", "w"); s != "" {
		t.Fatalf("empty sealed as %q", s)
	}
}

func TestKeyChange(t *testing.T) {
	oldBox, _ := New(keyA)
	s, _ := oldBox.Seal("secret", "w")

	other, _ := New(keyB)
	if _, _, err := other.Open(s, "w"); !errors.Is(err, ErrOpen) {
		t.Fatalf("a different key opened it: %v", err)
	}
	both, err := New(keyB, keyA)
	if err != nil {
		t.Fatal(err)
	}
	plain, stale, err := both.Open(s, "w")
	if err != nil || plain != "secret" || !stale {
		t.Fatalf("open with the old key = %q, %v, %v", plain, stale, err)
	}
	resealed, _ := both.Seal(plain, "w")
	if _, stale, err := other.Open(resealed, "w"); err != nil || stale {
		t.Fatalf("resealed value does not open with the new key alone: %v %v", stale, err)
	}
}

func TestBadKeysAndValues(t *testing.T) {
	if _, err := New("short"); err == nil {
		t.Error("short key accepted")
	}
	if _, err := New(keyA, "short"); err == nil {
		t.Error("short old key accepted")
	}
	if _, err := New(keyA, ""); err != nil {
		t.Errorf("empty old key refused: %v", err)
	}
	b, _ := New(keyA)
	for _, v := range []string{Prefix, Prefix + "!!!", Prefix + "AAAA"} {
		if _, _, err := b.Open(v, "w"); !errors.Is(err, ErrOpen) {
			t.Errorf("%q: %v", v, err)
		}
	}
}
