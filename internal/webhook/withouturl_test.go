package webhook

import (
	"errors"
	"net/url"
	"strings"
	"testing"
)

func TestWithoutURL(t *testing.T) {
	err := withoutURL(&url.Error{Op: "Post", URL: "https://hooks.example.com/in?token=secret123", Err: errors.New("connection refused")})
	if strings.Contains(err.Error(), "secret123") || !strings.Contains(err.Error(), "connection refused") {
		t.Errorf("the URL must not be kept: %v", err)
	}
	if withoutURL(nil) != nil {
		t.Error("nil stays nil")
	}
	plain := errors.New("unexpected status 500")
	if withoutURL(plain) != plain {
		t.Error("other errors are kept")
	}
}
