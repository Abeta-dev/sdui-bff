package domain_test

import (
	"errors"
	"math"
	"testing"

	"github.com/abeta-dev/sdui-bff/internal/domain"
)

func TestValidateQuantitiesAcceptsOrdersWithinBounds(t *testing.T) {
	t.Parallel()
	for name, req := range map[string]domain.ExpressOrderRequest{
		"empty":           {},
		"item count only": {ItemCount: domain.MaxOrderTotalItems},
		"max line":        {Items: map[string]int{"a": domain.MaxOrderItemQty}},
		"zero quantity":   {Items: map[string]int{"a": 0}},
		"max total":       {TotalUSD: domain.MaxOrderTotalUSD},
		"many lines at the item cap": {Items: map[string]int{
			"a": 999, "b": 999, "c": 999, "d": 999, "e": 999,
			"f": 999, "g": 999, "h": 999, "i": 999, "j": 9,
		}},
	} {
		if err := req.ValidateQuantities("sku"); err != nil {
			t.Errorf("%s: unexpected error %v", name, err)
		}
	}
}

func TestValidateQuantitiesRejectsOutOfBoundsAndOverflow(t *testing.T) {
	t.Parallel()
	for name, req := range map[string]domain.ExpressOrderRequest{
		"negative item count": {ItemCount: -1},
		"huge item count":     {ItemCount: domain.MaxOrderTotalItems + 1},
		"negative quantity":   {Items: map[string]int{"a": -1}},
		"line over cap":       {Items: map[string]int{"a": domain.MaxOrderItemQty + 1}},
		// 27e15 * a unit price overflows int64 into a negative total.
		"multiplication overflow": {Items: map[string]int{"avocados": 27000000000000000}},
		// Two lines above MaxInt/2 overflow a running item sum.
		"addition overflow": {Items: map[string]int{"a": math.MaxInt/2 + 1, "b": math.MaxInt/2 + 1}},
		"sum over item cap": {Items: map[string]int{
			"a": 999, "b": 999, "c": 999, "d": 999, "e": 999,
			"f": 999, "g": 999, "h": 999, "i": 999, "j": 999, "k": 999,
		}},
		"negative total":  {TotalUSD: -100},
		"total over cap":  {TotalUSD: domain.MaxOrderTotalUSD + 0.01},
		"NaN total":       {TotalUSD: math.NaN()},
		"infinite total":  {TotalUSD: math.Inf(1)},
		"-infinite total": {TotalUSD: math.Inf(-1)},
	} {
		if err := req.ValidateQuantities("sku"); !errors.Is(err, domain.ErrInvalidInput) {
			t.Errorf("%s: got %v, want ErrInvalidInput", name, err)
		}
	}
}

func TestLineTotals(t *testing.T) {
	t.Parallel()
	prices := map[string]int{"a": 250, "b": 1000, "c": 2000}
	items, cents, err := domain.ExpressOrderRequest{
		Items: map[string]int{"a": 2, "b": 1, "unknown": 3, "skipped": 0, "negative": -4},
	}.LineTotals(prices)
	if err != nil || items != 6 || cents != 1500 {
		t.Fatalf("LineTotals = (%d, %d, %v), want (6, 1500, nil)", items, cents, err)
	}

	// No validation first: LineTotals guards its own sums.
	for name, req := range map[string]domain.ExpressOrderRequest{
		"cents overflow": {Items: map[string]int{"b": math.MaxInt / 10}},
		"cents over cap": {Items: map[string]int{"c": 5001}},
		"items overflow": {Items: map[string]int{"x": math.MaxInt/2 + 1, "y": math.MaxInt/2 + 1}},
	} {
		if _, _, err := req.LineTotals(prices); !errors.Is(err, domain.ErrInvalidInput) {
			t.Errorf("%s: got %v, want ErrInvalidInput", name, err)
		}
	}

	// Exactly at the total cap ($20.00 x 5000 = $100,000) is accepted.
	if _, cents, err := (domain.ExpressOrderRequest{Items: map[string]int{"c": 5000}}).LineTotals(prices); err != nil || cents != int(domain.MaxOrderTotalUSD*100) {
		t.Fatalf("order at the cap = (%d, %v)", cents, err)
	}
}

func TestSummary(t *testing.T) {
	t.Parallel()
	prices := map[string]int{"a": 250}
	for name, tc := range map[string]struct {
		req       domain.ExpressOrderRequest
		wantItems int
		wantUSD   float64
	}{
		"priced items":         {domain.ExpressOrderRequest{Items: map[string]int{"a": 4}}, 4, 10},
		"total_usd wins":       {domain.ExpressOrderRequest{Items: map[string]int{"a": 4}, TotalUSD: 3.5}, 4, 3.5},
		"item_count fallback":  {domain.ExpressOrderRequest{ItemCount: 7}, 7, 0},
		"default single item":  {domain.ExpressOrderRequest{}, 1, 0},
		"unpriced items count": {domain.ExpressOrderRequest{Items: map[string]int{"zzz": 2}}, 2, 0},
	} {
		items, usd, err := tc.req.Summary(prices)
		if err != nil || items != tc.wantItems || usd != tc.wantUSD {
			t.Errorf("%s: Summary = (%d, %v, %v), want (%d, %v, nil)", name, items, usd, err, tc.wantItems, tc.wantUSD)
		}
	}
	if _, _, err := (domain.ExpressOrderRequest{Items: map[string]int{"a": math.MaxInt}}).Summary(prices); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("Summary should pass on LineTotals errors, got %v", err)
	}
}
