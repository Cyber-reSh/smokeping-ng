package main

import (
	"context"
	"testing"
)

func TestBootAppliesTheNumberOfDatabaseConnections(t *testing.T) {
	t.Setenv("SPNG_DATA_DIR", t.TempDir())
	st, mgr, err := boot(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := st.DB().Stats().MaxOpenConnections, mgr.Current().Int("store.connections"); got != want || want != 8 {
		t.Errorf("most open connections = %d, setting = %d, want both 8", got, want)
	}
	st.Close()

	t.Setenv("SPNG_STORE_CONNECTIONS", "3")
	st, _, err = boot(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if got := st.DB().Stats().MaxOpenConnections; got != 3 {
		t.Errorf("most open connections = %d, want the 3 of the setting", got)
	}
}
