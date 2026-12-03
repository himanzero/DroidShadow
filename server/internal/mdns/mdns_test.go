package mdns

import (
	"context"
	"strings"
	"testing"
)

func TestBuildInstanceName(t *testing.T) {
	got := buildInstanceName("My MacBook.local", "abcdef0123456789")
	if got != "DroidShadow-My-MacBook-abcdef01" {
		t.Fatalf("unexpected instance name: %q", got)
	}

	longHost := strings.Repeat("a", 80)
	longName := buildInstanceName(longHost, "1234567890")
	if len(longName) > 63 {
		t.Fatalf("instance name exceeds 63 chars: %d", len(longName))
	}
}

func TestStartValidation(t *testing.T) {
	ctx := context.Background()
	if _, err := Start(ctx, 0, "abc"); err == nil {
		t.Fatal("expected error for port 0")
	}
	if _, err := Start(ctx, 8766, ""); err == nil {
		t.Fatal("expected error for empty caFingerprint")
	}
}
