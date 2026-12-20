package settings

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/brightcolor/spng/internal/store"
)

func TestValuesThatTheStartDependsOnCannotBeSaved(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "spng.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	m, err := New(context.Background(), st, "", func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"server.listen", "data.dir", "security.key_file"} {
		err := m.Set(context.Background(), key, "/somewhere")
		if err == nil || !strings.Contains(err.Error(), "before the program starts") {
			t.Errorf("Set(%s) = %v, want a refusal that names the reason", key, err)
		}
	}
}
