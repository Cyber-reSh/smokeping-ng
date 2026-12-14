package settings

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/brightcolor/smokeping-ng/internal/config"
	"github.com/brightcolor/smokeping-ng/internal/store"
)

func noEnv(string) string { return "" }

func open(t *testing.T) (*store.Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "spng.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st, path
}

func TestSetSavesAndSurvivesRestart(t *testing.T) {
	st, _ := open(t)
	ctx := context.Background()
	m, err := New(ctx, st, "", noEnv)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Set(ctx, "check.step_seconds", "45"); err != nil {
		t.Fatal(err)
	}
	if got := m.Current().Int("check.step_seconds"); got != 45 {
		t.Fatalf("Current = %d, want 45", got)
	}
	m2, err := New(ctx, st, "", noEnv)
	if err != nil {
		t.Fatal(err)
	}
	if got := m2.Current().Int("check.step_seconds"); got != 45 {
		t.Fatalf("after restart = %d, want 45", got)
	}
}

func TestSetRejectsInvalidWithReadableErrorAndKeepsOldValue(t *testing.T) {
	st, _ := open(t)
	ctx := context.Background()
	m, _ := New(ctx, st, "", noEnv)
	err := m.Set(ctx, "check.step_seconds", "2")
	if err == nil || !strings.Contains(err.Error(), "between 5 and 3600") {
		t.Fatalf("want a range message, got %v", err)
	}
	if got := m.Current().Int("check.step_seconds"); got != 30 {
		t.Errorf("value changed by a rejected Set: %d", got)
	}
	if err := m.Set(ctx, "no.such", "1"); err == nil {
		t.Error("an unknown key must be rejected")
	}
}

func TestSavedValueBeatsFileAndResetFallsBackToFile(t *testing.T) {
	st, _ := open(t)
	ctx := context.Background()
	file := filepath.Join(t.TempDir(), "spng.conf")
	if err := os.WriteFile(file, []byte("check.step_seconds = 60\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := New(ctx, st, file, noEnv)
	if err != nil {
		t.Fatal(err)
	}
	if got := m.Current().Int("check.step_seconds"); got != 60 {
		t.Fatalf("file value = %d, want 60", got)
	}
	_ = m.Set(ctx, "check.step_seconds", "90")
	if got := m.Current().Int("check.step_seconds"); got != 90 {
		t.Fatalf("saved value = %d, want 90", got)
	}
	if err := m.Reset(ctx, "check.step_seconds"); err != nil {
		t.Fatal(err)
	}
	if got := m.Current().Int("check.step_seconds"); got != 60 {
		t.Fatalf("after reset = %d, want the file value 60", got)
	}
}

func TestOnChangeIsCalledWithNewValues(t *testing.T) {
	st, _ := open(t)
	ctx := context.Background()
	m, _ := New(ctx, st, "", noEnv)
	var seen []int
	m.OnChange(func(v config.Values) { seen = append(seen, v.Int("probe.icmp.count")) })
	_ = m.Set(ctx, "probe.icmp.count", "11")
	_ = m.Reset(ctx, "probe.icmp.count")
	if len(seen) != 2 || seen[0] != 11 || seen[1] != 20 {
		t.Fatalf("listener saw %v, want [11 20]", seen)
	}
}

func TestItemsDescribeEverySettingAndMarkSaved(t *testing.T) {
	st, _ := open(t)
	ctx := context.Background()
	m, _ := New(ctx, st, "", noEnv)
	_ = m.Set(ctx, "probe.icmp.count", "11")
	items := m.Items()
	if len(items) != len(config.Registry()) {
		t.Fatalf("%d items for %d settings", len(items), len(config.Registry()))
	}
	for _, it := range items {
		if it.Help == "" || it.Default == "" && !it.AllowEmpty {
			t.Errorf("item %s lacks help or default", it.Key)
		}
		if it.Key == "probe.icmp.count" && (!it.Saved || it.Value != "11" || it.Min == nil || *it.Min != 3 || *it.Max != 100) {
			t.Errorf("item = %+v", it)
		}
		if it.Key == "check.step_seconds" && it.Saved {
			t.Error("an untouched setting must not be marked as saved")
		}
	}
}

func TestInvalidSavedValueDoesNotPreventStart(t *testing.T) {
	st, _ := open(t)
	ctx := context.Background()
	if _, err := st.DB().Exec("INSERT INTO settings (key, value) VALUES ('check.step_seconds', '1')"); err != nil {
		t.Fatal(err)
	}
	m, err := New(ctx, st, "", noEnv)
	if err != nil {
		t.Fatalf("a bad saved value must not stop the server from starting: %v", err)
	}
	if got := m.Current().Int("check.step_seconds"); got != 30 {
		t.Errorf("the bad saved value must be ignored, got %d", got)
	}
	if len(m.Problems()) != 1 || !strings.Contains(m.Problems()[0], "check.step_seconds") {
		t.Errorf("the ignored value must be reported: %v", m.Problems())
	}
}

func TestItemsMarkSettingsThatNeedARestart(t *testing.T) {
	st, _ := open(t)
	m, _ := New(context.Background(), st, "", noEnv)
	restart := map[string]bool{}
	for _, it := range m.Items() {
		restart[it.Key] = it.Restart
	}
	if !restart["server.listen"] || !restart["data.dir"] {
		t.Errorf("server.listen and data.dir are read at start: %v", restart)
	}
	if restart["check.step_seconds"] {
		t.Error("check.step_seconds applies right away")
	}
}
