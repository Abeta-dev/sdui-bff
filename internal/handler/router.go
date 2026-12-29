package handler

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/abeta-dev/go-libs/ginmw"
	"github.com/abeta-dev/go-libs/httputil"
	"github.com/abeta-dev/go-libs/logger"
	"github.com/abeta-dev/go-libs/ratelimit"
	"github.com/abeta-dev/go-libs/sse"
	"github.com/abeta-dev/kmp/bff/pkg/sdui/analytics"
	"github.com/abeta-dev/sdui-bff/internal/domain"
	"github.com/abeta-dev/sdui-bff/internal/verticals/bites"
	"github.com/abeta-dev/sdui-bff/internal/verticals/fresh"
	"github.com/abeta-dev/sdui-bff/internal/verticals/mart"
	"github.com/abeta-dev/sdui-bff/internal/verticals/pay"
	"github.com/abeta-dev/sdui-bff/internal/verticals/pulse"
	"github.com/abeta-dev/sdui-bff/internal/verticals/spark"
	"github.com/abeta-dev/sdui-bff/internal/verticals/trade"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

const serviceName = "abeta-sdui-bff"

// Dependencies bundles all usecase ports, vertical mutation handlers, and security options
// required to assemble the Abeta SDUI Domain BFF HTTP router.
type Dependencies struct {
	Composer        domain.ScreenComposer
	Actions         domain.ActionExecutor
	Analytics       domain.AnalyticsService
	Push            domain.PushService
	NotificationHub *sse.Hub
	LayoutClient    domain.LayoutEngineClient
	Fresh           *fresh.Module
	Bites           *bites.Module
	Pulse           *pulse.Module
	Mart            *mart.Module
	Spark           *spark.Module
	Trade           *trade.Module
	Pay             *pay.Module
	JWTSecret       string
	// JWTIssuer and JWTAudience, when set, require matching "iss" and "aud" claims.
	JWTIssuer      string
	JWTAudience    string
	RateLimitRPS   float64
	Logger         *slog.Logger
	AllowedOrigins []string
	// AllowHeaderIdentity lets unauthenticated push and inbox calls choose their
	// tenant and user with X-Tenant-ID and X-User-ID. Leave it off outside local
	// demos: anyone could then act as any user.
	AllowHeaderIdentity bool
	// DBHealthCheck, when set, is called by /readyz; an error reports the
	// instance not ready (503). main wires it to the Postgres pool's Ping.
	DBHealthCheck func(context.Context) error
}

type bffHandler struct {
	deps Dependencies
}

// NewRouter constructs a configured Gin Engine with go-libs/ginmw middlewares,
// Brotli/gzip compression, SHA-256 ETag caching, OpenAPI 3.1 docs, and all vertical routes.
func NewRouter(deps Dependencies) *gin.Engine {
	log := deps.Logger
	if log == nil {
		log = logger.Default()
	}

	origins := deps.AllowedOrigins
	if len(origins) == 0 {
		origins = []string{"*"}
	}

	engine := gin.New()
	engine.Use(
		ginmw.RequestID(),
		ginmw.Recovery(ginmw.WithRecoveryLogger(log)),
		ginmw.SecurityHeaders(serviceName),
		ginmw.CORS(origins),
		ginmw.LimitBodyDefault(),
	)

	if deps.RateLimitRPS > 0 {
		capacity := max(int(math.Ceil(deps.RateLimitRPS)), 1)
		refillRate := max(time.Duration(float64(time.Second)/deps.RateLimitRPS), time.Nanosecond)
		limiter := ratelimit.NewTokenBucket(capacity, refillRate)
		engine.Use(ginmw.RateLimitWithLimiter(limiter))
	}

	engine.Use(CompressionMiddleware())

	h := &bffHandler{deps: deps}

	engine.GET("/healthz", h.healthz)
	engine.GET("/readyz", h.readyz)
	registerOpenAPIRoutes(engine, serviceName, strings.TrimSpace(deps.JWTSecret) != "")

	v1 := engine.Group("/api/v1")
	authEnabled := registerAuth(v1, deps, log)

	etag := ETagMiddleware(authEnabled)
	v1.GET("/apps", etag, h.listApps)
	v1.GET("/screens", etag, h.listScreens)
	v1.GET("/screens/:screenId", varyOnTargeting, etag, h.getScreen)

	v1.POST("/actions/execute", h.executeAction)
	v1.POST("/analytics/events", h.ingestAnalyticsEvents)
	v1.GET("/analytics/summary", h.getAnalyticsSummary)

	// Multi-platform Push Notifications & Durable Notification Inbox + SSE Stream
	v1.GET("/push/config", etag, h.getPushConfig)
	v1.GET("/push/devices", h.listPushDevices)
	v1.PUT("/push/devices", h.registerPushDevice)
	v1.DELETE("/push/devices/:deviceId", h.revokePushDevice)
	v1.GET("/push/preferences", h.getPushPreferences)
	v1.PATCH("/push/preferences", h.updatePushPreferences)
	v1.POST("/push/receipts", h.recordPushReceipt)
	v1.POST("/push/test", h.sendTestPush)
	v1.GET("/notifications", h.listNotifications)
	v1.POST("/notifications/read", h.markNotificationsRead)
	v1.GET("/notifications/stream", h.streamNotifications)

	v1.POST("/orders/express", h.placeFreshExpressOrder)
	v1.POST("/fresh/orders/express", h.placeFreshExpressOrder)
	v1.POST("/bites/orders", h.placeFoodOrder)
	v1.POST("/pulse/bookings", h.bookPulseTickets)
	v1.POST("/mart/orders", h.placeMartOrder)
	v1.POST("/spark/swipe", h.recordSparkSwipe)
	v1.POST("/trade/rfq", h.submitTradeRFQ)
	v1.POST("/pay/transfers", h.executePayTransfer)
	v1.POST("/pay/cards/controls", h.updatePayCardControls)

	return engine
}

// registerAuth installs JWT auth on v1 when deps.JWTSecret is set and reports
// whether it did. The secret lives in this router's middleware, not a package
// global. main refuses to start with a secret shorter than
// ginmw.MinJWTSecretBytes; a router built directly with one fails closed
// (every request gets 401).
func registerAuth(v1 *gin.RouterGroup, deps Dependencies, log *slog.Logger) bool {
	secret := strings.TrimSpace(deps.JWTSecret)
	if secret == "" {
		return false
	}
	if len(secret) < ginmw.MinJWTSecretBytes {
		log.Error("JWT_SECRET is shorter than the minimum; every authenticated request will be rejected",
			slog.Int("min_bytes", ginmw.MinJWTSecretBytes))
	}
	authOpts := []ginmw.AuthOption{ginmw.WithJWTSecret([]byte(secret))}
	if iss := strings.TrimSpace(deps.JWTIssuer); iss != "" {
		authOpts = append(authOpts, ginmw.WithJWTIssuer(iss))
	}
	if aud := strings.TrimSpace(deps.JWTAudience); aud != "" {
		authOpts = append(authOpts, ginmw.WithJWTAudience(aud))
	}
	v1.Use(ginmw.AuthMiddleware(authOpts...))
	return true
}

func (h *bffHandler) modeLabel() string {
	if h.deps.LayoutClient != nil && h.deps.LayoutClient.Enabled() {
		return "layout-engine"
	}
	return "standalone"
}

func (h *bffHandler) healthz(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"status":  "ok",
		"service": serviceName,
		"mode":    h.modeLabel(),
	})
}

func (h *bffHandler) readyz(c *gin.Context) {
	ctx := c.Request.Context()
	enabled := h.deps.LayoutClient != nil && h.deps.LayoutClient.Enabled()
	connected := enabled && h.deps.LayoutClient.HealthCheck(ctx)
	dbChecked := h.deps.DBHealthCheck != nil
	dbConnected := dbChecked && h.deps.DBHealthCheck(ctx) == nil

	// A configured layout engine that can't be reached means this instance would
	// serve fallback screens, and an unreachable database means push and inbox
	// calls would fail, so either reports not ready and load balancers skip it.
	status, label := http.StatusOK, "ready"
	if (enabled && !connected) || (dbChecked && !dbConnected) {
		status, label = http.StatusServiceUnavailable, "not_ready"
	}
	body := gin.H{
		"status":                  label,
		"service":                 serviceName,
		"mode":                    h.modeLabel(),
		"layout_engine_enabled":   enabled,
		"layout_engine_connected": connected,
	}
	if dbChecked {
		body["database_connected"] = dbConnected
	}
	c.JSON(status, body)
}

func (h *bffHandler) listApps(c *gin.Context) {
	if h.deps.Composer == nil {
		ginmw.RespondError(c, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "screen composer unavailable")
		return
	}
	ginmw.RespondSuccess(c, gin.H{"apps": h.deps.Composer.ListApps()})
}

func (h *bffHandler) listScreens(c *gin.Context) {
	if h.deps.Composer == nil {
		ginmw.RespondError(c, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "screen composer unavailable")
		return
	}
	ginmw.RespondSuccess(c, gin.H{"screens": h.deps.Composer.ListScreens()})
}

func (h *bffHandler) getScreen(c *gin.Context) {
	if h.deps.Composer == nil {
		ginmw.RespondError(c, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "screen composer unavailable")
		return
	}

	city := strings.TrimSpace(c.Query("city"))
	if city == "" {
		city = strings.TrimSpace(c.GetHeader("X-City"))
	}

	extra := make(map[string]string)
	for key, vals := range c.Request.URL.Query() {
		switch key {
		case "q", "filter", "city", "cursor":
			continue
		default:
			if len(vals) > 0 && strings.TrimSpace(vals[0]) != "" {
				extra[key] = strings.TrimSpace(vals[0])
			}
		}
	}

	req := domain.ScreenRequest{
		ScreenID:    c.Param("screenId"),
		Query:       c.Query("q"),
		Filter:      c.Query("filter"),
		City:        city,
		Platform:    strings.TrimSpace(c.GetHeader("X-Platform")),
		UserSegment: strings.TrimSpace(c.GetHeader("X-User-Segment")),
		WindowClass: strings.TrimSpace(c.GetHeader("X-Window-Class")),
		TenantID:    screenTenantID(c),
		Cursor:      c.Query("cursor"),
		Extra:       extra,
	}

	page, source, err := h.deps.Composer.GetScreen(c.Request.Context(), req)
	if err != nil {
		respondDomainError(c, err)
		return
	}

	if source != "" {
		c.Header("X-SDUI-Source", source)
	}
	ginmw.RespondSuccess(c, page)
}

// screenTenantID returns the tenant a screen is rendered for: the signed
// tenant_id claim when the request carries JWT claims with one, else the
// X-Tenant-ID header. A header can't override the claim, so an authenticated
// caller can't read another tenant's CMS screens.
func screenTenantID(c *gin.Context) string {
	if claims := ginmw.GetClaims(c); claims != nil {
		// Authenticated requests never read X-Tenant-ID: a token without a
		// tenant_id claim gets "" and the composer applies the default tenant.
		if claims.TenantID == uuid.Nil {
			return ""
		}
		return claims.TenantID.String()
	}
	return strings.TrimSpace(c.GetHeader("X-Tenant-ID"))
}

func (h *bffHandler) executeAction(c *gin.Context) {
	if h.deps.Actions == nil {
		ginmw.RespondError(c, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "action executor unavailable")
		return
	}

	rawBody, err := io.ReadAll(c.Request.Body)
	if err != nil {
		ginmw.RespondErrorWithDetail(c, http.StatusBadRequest, "VALIDATION_ERROR", "invalid action payload", err.Error())
		return
	}

	var req domain.ActionExecuteRequest
	if err := json.Unmarshal(rawBody, &req); err != nil {
		ginmw.RespondErrorWithDetail(c, http.StatusBadRequest, "VALIDATION_ERROR", "invalid action payload", err.Error())
		return
	}

	// Compatibility bridge for KMP trigger-envelope callers.
	if strings.TrimSpace(req.ActionType) == "" {
		var envelope struct {
			Trigger *struct {
				ID      string         `json:"id"`
				Type    string         `json:"type"`
				Payload map[string]any `json:"payload"`
			} `json:"trigger"`
		}
		if json.Unmarshal(rawBody, &envelope) == nil && envelope.Trigger != nil {
			req.ActionID = envelope.Trigger.ID
			req.ActionType = envelope.Trigger.Type
			req.Payload = envelope.Trigger.Payload
		}
	}

	res, err := h.deps.Actions.Execute(c.Request.Context(), req)
	if err != nil {
		respondDomainError(c, err)
		return
	}
	ginmw.RespondSuccess(c, res)
}

func (h *bffHandler) placeFreshExpressOrder(c *gin.Context) {
	if h.deps.Fresh == nil {
		ginmw.RespondError(c, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "fresh vertical unavailable")
		return
	}
	var req domain.ExpressOrderRequest
	if !bindOptionalJSON(c, &req, "invalid express order payload") {
		return
	}
	res, err := h.deps.Fresh.PlaceExpressOrder(c.Request.Context(), req)
	if err != nil {
		respondDomainError(c, err)
		return
	}
	ginmw.RespondSuccess(c, res)
}

func (h *bffHandler) placeFoodOrder(c *gin.Context) {
	if h.deps.Bites == nil {
		ginmw.RespondError(c, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "bites vertical unavailable")
		return
	}
	var req domain.ExpressOrderRequest
	if !bindOptionalJSON(c, &req, "invalid food order payload") {
		return
	}
	res, err := h.deps.Bites.PlaceFoodOrder(c.Request.Context(), req)
	if err != nil {
		respondDomainError(c, err)
		return
	}
	ginmw.RespondSuccess(c, res)
}

func (h *bffHandler) bookPulseTickets(c *gin.Context) {
	if h.deps.Pulse == nil {
		ginmw.RespondError(c, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "pulse vertical unavailable")
		return
	}
	var req domain.BookingRequest
	if !bindOptionalJSON(c, &req, "invalid booking payload") {
		return
	}
	res, err := h.deps.Pulse.BookTickets(c.Request.Context(), req)
	if err != nil {
		respondDomainError(c, err)
		return
	}
	ginmw.RespondSuccess(c, res)
}

func (h *bffHandler) placeMartOrder(c *gin.Context) {
	if h.deps.Mart == nil {
		ginmw.RespondError(c, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "mart vertical unavailable")
		return
	}
	var req domain.ExpressOrderRequest
	if !bindOptionalJSON(c, &req, "invalid marketplace order payload") {
		return
	}
	res, err := h.deps.Mart.PlaceOrder(c.Request.Context(), req)
	if err != nil {
		respondDomainError(c, err)
		return
	}
	ginmw.RespondSuccess(c, res)
}

func (h *bffHandler) recordSparkSwipe(c *gin.Context) {
	if h.deps.Spark == nil {
		ginmw.RespondError(c, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "spark vertical unavailable")
		return
	}
	var req domain.SwipeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginmw.RespondErrorWithDetail(c, http.StatusBadRequest, "VALIDATION_ERROR", "invalid swipe payload", err.Error())
		return
	}
	res, err := h.deps.Spark.RecordSwipe(c.Request.Context(), req)
	if err != nil {
		respondDomainError(c, err)
		return
	}
	ginmw.RespondSuccess(c, res)
}

func (h *bffHandler) submitTradeRFQ(c *gin.Context) {
	if h.deps.Trade == nil {
		ginmw.RespondError(c, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "trade vertical unavailable")
		return
	}
	var req domain.RFQRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginmw.RespondErrorWithDetail(c, http.StatusBadRequest, "VALIDATION_ERROR", "invalid RFQ payload", err.Error())
		return
	}
	res, err := h.deps.Trade.SubmitRFQ(c.Request.Context(), req)
	if err != nil {
		respondDomainError(c, err)
		return
	}
	ginmw.RespondSuccess(c, res)
}

func (h *bffHandler) executePayTransfer(c *gin.Context) {
	if h.deps.Pay == nil {
		ginmw.RespondError(c, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "pay vertical unavailable")
		return
	}
	var req domain.TransferRequest
	if !bindOptionalJSON(c, &req, "invalid transfer payload") {
		return
	}
	res, err := h.deps.Pay.ExecuteTransfer(c.Request.Context(), req)
	if err != nil {
		respondDomainError(c, err)
		return
	}
	ginmw.RespondSuccess(c, res)
}

func (h *bffHandler) updatePayCardControls(c *gin.Context) {
	if h.deps.Pay == nil {
		ginmw.RespondError(c, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "pay vertical unavailable")
		return
	}
	var req domain.CardControlRequest
	if !bindOptionalJSON(c, &req, "invalid card controls payload") {
		return
	}
	res, err := h.deps.Pay.UpdateCardControls(c.Request.Context(), req)
	if err != nil {
		respondDomainError(c, err)
		return
	}
	ginmw.RespondSuccess(c, res)
}

func (h *bffHandler) ingestAnalyticsEvents(c *gin.Context) {
	if h.deps.Analytics == nil {
		ginmw.RespondError(c, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "analytics service unavailable")
		return
	}
	var req analytics.BatchRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginmw.RespondErrorWithDetail(c, http.StatusBadRequest, "VALIDATION_ERROR", "invalid analytics batch payload", err.Error())
		return
	}
	res, err := h.deps.Analytics.IngestBatch(c.Request.Context(), req)
	if err != nil {
		respondDomainError(c, err)
		return
	}
	ginmw.RespondSuccess(c, res)
}

func (h *bffHandler) getAnalyticsSummary(c *gin.Context) {
	if h.deps.Analytics == nil {
		ginmw.RespondError(c, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "analytics service unavailable")
		return
	}
	summary, err := h.deps.Analytics.Summary(c.Request.Context())
	if err != nil {
		respondDomainError(c, err)
		return
	}
	ginmw.RespondSuccess(c, summary)
}

func bindOptionalJSON(c *gin.Context, dst any, errMsg string) bool {
	if c.Request.Body == nil || c.Request.ContentLength == 0 {
		return true
	}
	if err := c.ShouldBindJSON(dst); err != nil && !errors.Is(err, io.EOF) {
		ginmw.RespondErrorWithDetail(c, http.StatusBadRequest, "VALIDATION_ERROR", errMsg, err.Error())
		return false
	}
	return true
}

func respondDomainError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, domain.ErrScreenNotFound), errors.Is(err, domain.ErrNotFound):
		ginmw.RespondError(c, http.StatusNotFound, "NOT_FOUND", err.Error())
	case errors.Is(err, domain.ErrInvalidInput):
		ginmw.RespondError(c, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
	case errors.Is(err, domain.ErrUpstream):
		ginmw.RespondError(c, http.StatusBadGateway, "UPSTREAM_ERROR", "layout engine request failed")
	default:
		ginmw.RespondError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "internal server error")
	}
}

// targetingHeaders are the request headers getScreen uses to pick a screen
// variant. Listing them in Vary keeps a shared cache from serving one city's,
// tenant's or platform's screen to another.
var targetingHeaders = []string{"X-City", "X-Platform", "X-User-Segment", "X-Window-Class", "X-Tenant-ID"}

// varyOnTargeting merges targetingHeaders into the Vary header set by the
// compression middleware, so the response carries one deduplicated Vary line.
func varyOnTargeting(c *gin.Context) {
	httputil.MergeVaryHeaders(c.Writer.Header(), targetingHeaders...)
	c.Next()
}
