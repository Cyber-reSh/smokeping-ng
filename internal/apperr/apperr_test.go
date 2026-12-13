package apperr

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestErrorStringContainsMessageAndHint(t *testing.T) {
	err := New("host_unresolvable", "The name \"x.example\" could not be resolved.", "Check the spelling or the DNS settings.")
	got := err.Error()
	if !strings.Contains(got, "could not be resolved") || !strings.Contains(got, "Check the spelling") {
		t.Fatalf("Error() = %q, want message and hint", got)
	}
}

func TestErrorWithoutHintHasNoTrailingSpace(t *testing.T) {
	err := New("c", "Something happened.", "")
	if got := err.Error(); got != "Something happened." {
		t.Fatalf("Error() = %q", got)
	}
}

func TestIsMatchesByCodeThroughWrapping(t *testing.T) {
	sentinel := New("not_found", "The item does not exist.", "Reload the list.")
	other := New("not_found", "The target 7 does not exist.", "Reload the tree.")
	wrapped := fmt.Errorf("lookup: %w", other)
	if !errors.Is(wrapped, sentinel) {
		t.Fatal("errors.Is must match errors with the same code")
	}
	if errors.Is(wrapped, New("other", "x", "")) {
		t.Fatal("errors.Is must not match a different code")
	}
}

func TestAsExtractsError(t *testing.T) {
	var target *Error
	err := fmt.Errorf("outer: %w", New("c", "m", "h"))
	if !errors.As(err, &target) || target.Code != "c" || target.Hint != "h" {
		t.Fatalf("errors.As failed: %+v", target)
	}
}
