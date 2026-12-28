package bites

import (
	"context"
	"testing"

	"github.com/abeta-dev/sdui-bff/internal/domain"
	"github.com/abeta-dev/sdui-bff/internal/verticals/recordcap"
)

func TestPlaceFoodOrderKeepsOnlyRecentOrders(t *testing.T) {
	t.Parallel()
	m := New()
	for i := 0; i < recordcap.MaxRecords+5; i++ {
		if _, err := m.PlaceFoodOrder(context.Background(), domain.ExpressOrderRequest{
			Items: map[string]int{"ghee_roast_dosa": 1},
		}); err != nil {
			t.Fatalf("PlaceFoodOrder %d: %v", i, err)
		}
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if len(m.orders) != recordcap.MaxRecords || len(m.orderIDs) != recordcap.MaxRecords {
		t.Fatalf("kept %d orders / %d ids, want %d", len(m.orders), len(m.orderIDs), recordcap.MaxRecords)
	}
	if _, ok := m.orders[m.latestOrderID]; !ok {
		t.Fatal("the latest order was dropped")
	}
}
