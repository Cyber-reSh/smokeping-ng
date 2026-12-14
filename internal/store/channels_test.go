package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestChannelsKeepTheirValuesAndTheResultOfTheLastDelivery(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "spng.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	c, err := st.CreateChannel(ctx, Channel{Name: " Phone ", Scheme: "ntfy", URLSealed: "sealed", Enabled: true, SendEnded: false})
	if err != nil {
		t.Fatal(err)
	}
	if c.Name != "Phone" || c.URLSealed != "sealed" || !c.Enabled || c.SendEnded || c.LastAt != nil || c.LastOK != nil {
		t.Errorf("created %+v", c)
	}
	when := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	if err := st.RecordDelivery(ctx, c.ID, when, false, "refused"); err != nil {
		t.Fatal(err)
	}
	c.Name, c.Enabled = "Mobile", false
	if err := st.UpdateChannel(ctx, c); err != nil {
		t.Fatal(err)
	}
	got, _ := st.GetChannel(ctx, c.ID)
	if got.Name != "Mobile" || got.Enabled || got.LastOK == nil || *got.LastOK || got.LastError != "refused" || !got.LastAt.Equal(when) {
		t.Errorf("after update %+v, want new values and the old delivery result", got)
	}
	if err := st.DeleteChannel(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetChannel(ctx, c.ID); err == nil {
		t.Error("a deleted channel must be gone")
	}
	if err := st.DeleteChannel(ctx, c.ID); err == nil {
		t.Error("deleting twice must report that the channel does not exist")
	}
}
