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
