package pay_test

import (
	"context"
	"errors"
	"math"
	"testing"

	"github.com/abeta-dev/sdui-bff/internal/domain"
	"github.com/abeta-dev/sdui-bff/internal/verticals/pay"
)

func TestExecuteTransferRejectsHugeAndNonFiniteUSD(t *testing.T) {
	t.Parallel()
	mod := pay.New()
	for _, amount := range []float64{1e20, 2500.01, math.Inf(1), math.NaN()} {
		_, err := mod.ExecuteTransfer(context.Background(), domain.TransferRequest{
			Recipient: "@maya.chen",
			AmountUSD: amount,
		})
		if !errors.Is(err, domain.ErrInvalidInput) {
			t.Errorf("AmountUSD %v: got %v, want ErrInvalidInput", amount, err)
		}
	}
	if _, err := mod.ExecuteTransfer(context.Background(), domain.TransferRequest{
		Recipient: "@maya.chen",
		AmountUSD: 2500,
	}); err != nil {
		t.Errorf("AmountUSD 2500 at the limit: %v", err)
	}
}

func TestExecuteTransferAmountEdgeCases(t *testing.T) {
	t.Parallel()
	mod := pay.New()
	rejected := []domain.TransferRequest{
		{Recipient: "@maya.chen", AmountUSD: 0.001},                  // rounds to 0 cents
		{Recipient: "@maya.chen", AmountUSD: 0.004},                  // rounds to 0 cents
		{Recipient: "@maya.chen", AmountCents: 500, AmountUSD: 1e20}, // cents set, USD over the cap
		{Recipient: "@maya.chen", AmountCents: 500, AmountUSD: math.NaN()},
		{Recipient: "@maya.chen", AmountCents: 250001}, // cents over the cap
		{Recipient: "@maya.chen", AmountCents: -1},
	}
	for _, req := range rejected {
		if _, err := mod.ExecuteTransfer(context.Background(), req); !errors.Is(err, domain.ErrInvalidInput) {
			t.Errorf("%+v: got %v, want ErrInvalidInput", req, err)
		}
	}

	res, err := mod.ExecuteTransfer(context.Background(), domain.TransferRequest{Recipient: "@maya.chen", AmountUSD: 0.005})
	if err != nil || res.Data["amount_usd"] != 0.01 {
		t.Errorf("AmountUSD 0.005 should round up to $0.01: data=%v err=%v", res.Data, err)
	}
	res, err = mod.ExecuteTransfer(context.Background(), domain.TransferRequest{Recipient: "@maya.chen", AmountCents: 500, AmountUSD: 1})
	if err != nil || res.Data["amount_usd"] != 5.0 {
		t.Errorf("amount_cents should win over amount_usd: data=%v err=%v", res.Data, err)
	}
	res, err = mod.ExecuteTransfer(context.Background(), domain.TransferRequest{Recipient: "@maya.chen"})
	if err != nil || res.Data["amount_usd"] != 125.0 {
		t.Errorf("no amount should use the $125 default: data=%v err=%v", res.Data, err)
	}
}

func TestUpdateCardControlsRejectsNonFiniteLimit(t *testing.T) {
	t.Parallel()
	mod := pay.New()
	for _, limit := range []float64{math.NaN(), math.Inf(1), math.Inf(-1), -1, 499, 15000.01} {
		if _, err := mod.UpdateCardControls(context.Background(), domain.CardControlRequest{SpendLimitUSD: limit}); !errors.Is(err, domain.ErrInvalidInput) {
			t.Errorf("SpendLimitUSD %v: got %v, want ErrInvalidInput", limit, err)
		}
	}
	res, err := mod.UpdateCardControls(context.Background(), domain.CardControlRequest{SpendLimitUSD: 7500})
	if err != nil || res.Data["spend_limit_usd"] != 7500.0 {
		t.Errorf("valid limit: data=%v err=%v", res.Data, err)
	}
}
