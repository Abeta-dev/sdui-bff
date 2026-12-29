// Package domain defines pure business entities, request/response models,
// and Clean Architecture ports for the Abeta SDUI Domain BFF.
// It must never import Gin, net/http, or any infrastructure/handler package.
package domain

import (
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/abeta-dev/kmp/bff/pkg/sdui/actions"
)

// Sentinel domain errors mapped to structured API responses by the handler layer.
var (
	ErrScreenNotFound = errors.New("screen not found")
	ErrInvalidInput   = errors.New("invalid input")
	ErrNotFound       = errors.New("resource not found")
	// ErrUpstream reports that an upstream dependency (the layout engine)
	// failed, as opposed to the screen not existing.
	ErrUpstream = errors.New("upstream request failed")
)

// AppDescriptor describes a single vertical application exposed in the 7-in-1 Super-App catalog.
type AppDescriptor struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Tagline     string   `json:"tagline"`
	Category    string   `json:"category"`
	TenantID    string   `json:"tenant_id"`
	EntryScreen string   `json:"entry_screen"`
	ThemePreset string   `json:"theme_preset"`
	Screens     []string `json:"screens"`
}

// ScreenSummary describes a discoverable screen route in GET /api/v1/screens.
type ScreenSummary struct {
	ScreenID    string `json:"screen_id"`
	Title       string `json:"title"`
	Vertical    string `json:"vertical"`
	Description string `json:"description"`
}

// ScreenRequest captures targeting headers and query parameters for rendering an SDUI screen.
type ScreenRequest struct {
	ScreenID    string
	Query       string
	Filter      string
	City        string
	Platform    string
	UserSegment string
	WindowClass string
	TenantID    string
	Cursor      string
	Extra       map[string]string
}

// ActionExecuteRequest mirrors the KMP client payload sent to POST /api/v1/actions/execute.
type ActionExecuteRequest struct {
	ActionID   string         `json:"action_id"`
	ActionType string         `json:"action_type"`
	Payload    map[string]any `json:"payload,omitempty"`
}

// ActionResult is returned by POST /api/v1/actions/execute and domain mutation endpoints,
// carrying SDUI follow_up_actions that RemoteApiCallExecutor dispatches automatically.
type ActionResult struct {
	Status          string                  `json:"status"`
	Message         string                  `json:"message,omitempty"`
	FollowUpActions []actions.ActionTrigger `json:"follow_up_actions,omitempty"`
	Data            map[string]any          `json:"data,omitempty"`
}

// ExpressOrderRequest represents an instant checkout submission across commerce verticals.
type ExpressOrderRequest struct {
	Vertical  string         `json:"vertical,omitempty"`
	Items     map[string]int `json:"items,omitempty"`
	Address   string         `json:"address,omitempty"`
	Coupon    string         `json:"coupon,omitempty"`
	Payment   string         `json:"payment,omitempty"`
	Notes     string         `json:"notes,omitempty"`
	ItemCount int            `json:"item_count,omitempty"`
	TotalUSD  float64        `json:"total_usd,omitempty"`
}

// Order bounds shared by the commerce verticals (Fresh, Bites, Mart). They keep
// every quantity and total far below the int range, so the running sums in
// ValidateQuantities and LineTotals can't overflow into a negative or $0 order.
const (
	// MaxOrderItemQty is the largest quantity accepted for one item.
	MaxOrderItemQty = 999
	// MaxOrderTotalItems is the largest item count accepted for one order,
	// whether given as item_count or summed over items.
	MaxOrderTotalItems = 9999
	// MaxOrderTotalUSD is the largest order total accepted, given as total_usd
	// or computed from catalog prices.
	MaxOrderTotalUSD = 100000.0
)

// maxOrderTotalCents is MaxOrderTotalUSD in cents.
const maxOrderTotalCents = int(MaxOrderTotalUSD * 100)

// ValidateQuantities rejects an item_count, item quantity or total_usd that is
// negative, not finite or above the order bounds, and an order whose item
// quantities sum to more than MaxOrderTotalItems. itemNoun names an item in
// the error, such as "sku" or "dish".
func (r ExpressOrderRequest) ValidateQuantities(itemNoun string) error {
	if r.ItemCount < 0 || r.ItemCount > MaxOrderTotalItems {
		return fmt.Errorf("%w: item_count must be between 0 and %d", ErrInvalidInput, MaxOrderTotalItems)
	}
	if math.IsNaN(r.TotalUSD) || math.IsInf(r.TotalUSD, 0) || r.TotalUSD < 0 || r.TotalUSD > MaxOrderTotalUSD {
		return fmt.Errorf("%w: total_usd must be a finite amount between 0 and %.0f", ErrInvalidInput, MaxOrderTotalUSD)
	}
	sum := 0
	for id, qty := range r.Items {
		if qty < 0 || qty > MaxOrderItemQty {
			return fmt.Errorf("%w: quantity for %s %q must be between 0 and %d", ErrInvalidInput, itemNoun, id, MaxOrderItemQty)
		}
		// Compare before adding so the sum never passes the bound.
		if qty > MaxOrderTotalItems-sum {
			return fmt.Errorf("%w: order cannot hold more than %d items", ErrInvalidInput, MaxOrderTotalItems)
		}
		sum += qty
	}
	return nil
}

// LineTotals sums the positive item quantities and, for items listed in
// priceCents, their cost in cents. It returns ErrInvalidInput when either sum
// would pass MaxOrderTotalItems or MaxOrderTotalUSD; every check runs before
// the addition or multiplication it guards, so neither sum can overflow.
func (r ExpressOrderRequest) LineTotals(priceCents map[string]int) (items, cents int, err error) {
	for id, qty := range r.Items {
		if qty <= 0 {
			continue
		}
		if qty > MaxOrderTotalItems-items {
			return 0, 0, fmt.Errorf("%w: order cannot hold more than %d items", ErrInvalidInput, MaxOrderTotalItems)
		}
		items += qty
		unit, ok := priceCents[id]
		if !ok || unit <= 0 {
			continue
		}
		if qty > (maxOrderTotalCents-cents)/unit {
			return 0, 0, fmt.Errorf("%w: order total cannot exceed $%.0f", ErrInvalidInput, MaxOrderTotalUSD)
		}
		cents += unit * qty
	}
	return items, cents, nil
}

// Summary returns the order's item count and total for the commerce
// verticals. The count is the summed item quantities, else item_count, else 1.
// The total is total_usd when given, else the catalog total from priceCents
// (0 when no listed item was ordered). Errors come from LineTotals.
func (r ExpressOrderRequest) Summary(priceCents map[string]int) (items int, totalUSD float64, err error) {
	items, cents, err := r.LineTotals(priceCents)
	if err != nil {
		return 0, 0, err
	}
	if items == 0 {
		items = max(r.ItemCount, 1)
	}
	totalUSD = r.TotalUSD
	if totalUSD <= 0 {
		totalUSD = float64(cents) / 100.0
	}
	return items, totalUSD, nil
}

// BookingRequest represents an event/movie/dining ticket reservation for Abeta Pulse.
type BookingRequest struct {
	EventID   string `json:"event_id"`
	EventName string `json:"event_name,omitempty"`
	SeatTier  string `json:"seat_tier"`
	Tier      string `json:"tier,omitempty"`
	Quantity  int    `json:"quantity"`
	City      string `json:"city,omitempty"`
}

// SwipeRequest represents a profile swipe decision for Abeta Spark.
type SwipeRequest struct {
	ProfileID string `json:"profile_id"`
	Direction string `json:"direction"`        // like | nope | super_like | undo | reset
	Action    string `json:"action,omitempty"` // alias for direction
}

// SparkMatch represents a persisted mutual match in Abeta Spark.
type SparkMatch struct {
	MatchID    string    `json:"match_id"`
	ProfileID  string    `json:"profile_id"`
	Name       string    `json:"name"`
	Role       string    `json:"role"`
	City       string    `json:"city"`
	SuperLiked bool      `json:"super_liked"`
	MatchedAt  time.Time `json:"matched_at"`
}

// RFQRequest represents a B2B Request For Quotation submitted via Abeta Trade.
type RFQRequest struct {
	SupplierID   string `json:"supplier_id"`
	ProductName  string `json:"product_name"`
	Quantity     int    `json:"quantity"`
	CompanyName  string `json:"company_name"`
	Company      string `json:"company,omitempty"` // alias for company_name
	ContactEmail string `json:"contact_email"`
	Email        string `json:"email,omitempty"` // alias for contact_email
	DeliveryCity string `json:"delivery_city,omitempty"`
	Notes        string `json:"notes,omitempty"`
}

// RFQRecord represents a persisted B2B quotation tracking entry in Abeta Trade.
type RFQRecord struct {
	QuoteID      string    `json:"quote_id"`
	SupplierID   string    `json:"supplier_id"`
	ProductName  string    `json:"product_name"`
	Quantity     int       `json:"quantity"`
	CompanyName  string    `json:"company_name"`
	ContactEmail string    `json:"contact_email"`
	Status       string    `json:"status"`
	CreatedAt    time.Time `json:"created_at"`
}

// TransferRequest represents an instant P2P or scheduled transfer request for Abeta Pay.
type TransferRequest struct {
	Recipient     string  `json:"recipient"`
	AmountUSD     float64 `json:"amount_usd,omitempty"`
	AmountCents   int     `json:"amount_cents,omitempty"`
	Currency      string  `json:"currency,omitempty"`
	Speed         string  `json:"speed,omitempty"`          // instant | scheduled | autopay
	FundingSource string  `json:"funding_source,omitempty"` // checking | cashback_wallet | reserve
	Pin           string  `json:"pin,omitempty"`
	Memo          string  `json:"memo,omitempty"`
	Note          string  `json:"note,omitempty"` // alias for memo
}

// CardControlRequest represents a smart metal card security & spend-limit update for Abeta Pay.
type CardControlRequest struct {
	CardID        string  `json:"card_id,omitempty"`
	Frozen        *bool   `json:"frozen,omitempty"`
	International *bool   `json:"international,omitempty"`
	Contactless   *bool   `json:"contactless,omitempty"`
	SpendLimitUSD float64 `json:"spend_limit_usd,omitempty"`
}

// TransferRecord represents a persisted P2P transfer settlement in Abeta Pay.
type TransferRecord struct {
	TransferID    string    `json:"transfer_id"`
	Recipient     string    `json:"recipient"`
	AmountUSD     float64   `json:"amount_usd"`
	FeeUSD        float64   `json:"fee_usd"`
	CashbackUSD   float64   `json:"cashback_usd"`
	Currency      string    `json:"currency"`
	Speed         string    `json:"speed"`
	FundingSource string    `json:"funding_source"`
	Memo          string    `json:"memo,omitempty"`
	Status        string    `json:"status"`
	CreatedAt     time.Time `json:"created_at"`
}
