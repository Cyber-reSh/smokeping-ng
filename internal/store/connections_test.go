package store

import (
	"context"
	"sync"
	"testing"
)

func TestTheStoreKeepsItsConnectionsOpenForTheNextRequests(t *testing.T) {
	s := openTemp(t)
	s.SetConnections(4)
	if got := s.DB().Stats().MaxOpenConnections; got != 4 {
		t.Fatalf("most open connections = %d, want 4", got)
	}
	// Three waves of requests at the same time, as a browser sends them.
	for wave := 0; wave < 3; wave++ {
		var wg sync.WaitGroup
		for i := 0; i < 40; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if _, err := s.ListChecks(context.Background()); err != nil {
					t.Error(err)
				}
			}()
		}
		wg.Wait()
	}
	stats := s.DB().Stats()
	if stats.OpenConnections > 4 {
		t.Errorf("open connections = %d, want at most 4", stats.OpenConnections)
	}
	// A connection that is closed after its request has to be opened again for the next one, and every new
	// connection reads the whole schema first.
	if stats.MaxIdleClosed != 0 {
		t.Errorf("%d connections were closed while idle; they have to stay for the next request", stats.MaxIdleClosed)
	}
}

func TestSetConnectionsIgnoresAValueBelowOne(t *testing.T) {
	s := openTemp(t)
	s.SetConnections(3)
	s.SetConnections(0)
	if got := s.DB().Stats().MaxOpenConnections; got != 3 {
		t.Errorf("most open connections = %d after a value of 0, want the 3 from before", got)
	}
}
