package spark

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/abeta-dev/sdui-bff/internal/domain"
	"github.com/abeta-dev/sdui-bff/internal/verticals/recordcap"
)

func TestSwipeStateIsCappedUnderConcurrentDynamicProfiles(t *testing.T) {
	t.Parallel()
	m := New()
	const workers, perWorker = 8, (recordcap.MaxRecords + 200) / 8
	var wg sync.WaitGroup
	for w := range workers {
		wg.Go(func() {
			for i := range perWorker {
				// Dynamic spark_* profiles are MutualLike, so each like is also a match.
				req := domain.SwipeRequest{ProfileID: fmt.Sprintf("spark_w%d_%d", w, i), Direction: "like"}
				if _, err := m.RecordSwipe(context.Background(), req); err != nil {
					t.Errorf("RecordSwipe: %v", err)
					return
				}
				_ = m.Matches()
			}
		})
	}
	wg.Wait()

	m.mu.RLock()
	defer m.mu.RUnlock()
	if len(m.swipedIDs) != recordcap.MaxRecords || len(m.swipedSet) != recordcap.MaxRecords {
		t.Fatalf("kept %d swiped ids / %d set entries, want %d each", len(m.swipedIDs), len(m.swipedSet), recordcap.MaxRecords)
	}
	for _, id := range m.swipedIDs {
		if !m.swipedSet[id] {
			t.Fatalf("swipedSet lost kept id %q", id)
		}
	}
	if len(m.matches) != recordcap.MaxRecords {
		t.Fatalf("kept %d matches, want %d", len(m.matches), recordcap.MaxRecords)
	}
	if got := m.remainingLocked(); got != len(m.profiles) {
		t.Fatalf("remaining = %d, want all %d seeded profiles (only dynamic ones were swiped)", got, len(m.profiles))
	}
}
