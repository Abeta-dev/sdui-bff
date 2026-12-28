package handler

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/abeta-dev/go-libs/ginmw"
	"github.com/abeta-dev/go-libs/sse"
	"github.com/abeta-dev/sdui-bff/internal/domain"
	"github.com/abeta-dev/sdui-bff/internal/infra/pushstore"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

const (
	defaultPushTenantID = "abeta-default"
	defaultPushUserID   = "demo-user"
)

// resolvePushIdentity returns the tenant and user that push and inbox calls act
// for, or writes an error response and returns ok=false.
//
// With JWT claims, identity comes only from the signed token: the user is the
// subject (else user_id) and the tenant is tenant_id (else the default tenant).
// A token with neither subject nor user_id gets 401 instead of falling back to
// the demo user or to headers, so distinct callers are never merged. Without
// claims, the X-Tenant-ID and X-User-ID headers are honoured only when
// Dependencies.AllowHeaderIdentity is set (local demos and tests); otherwise
// every unauthenticated caller shares the demo identity, so nobody can read or
// act on another user's inbox or devices by setting a header.
func (h *bffHandler) resolvePushIdentity(c *gin.Context) (tenantID, userID string, ok bool) {
	if claims := ginmw.GetClaims(c); claims != nil {
		userID = strings.TrimSpace(claims.Subject)
		if userID == "" && claims.UserID != uuid.Nil {
			userID = claims.UserID.String()
		}
		if userID == "" {
			ginmw.RespondError(c, http.StatusUnauthorized, "UNAUTHORIZED", "token has no subject or user_id claim")
			return "", "", false
		}
		tenantID = defaultPushTenantID
		if claims.TenantID != uuid.Nil {
			tenantID = claims.TenantID.String()
		}
		return tenantID, userID, true
	}

	tenantID, userID = defaultPushTenantID, defaultPushUserID
	if h.deps.AllowHeaderIdentity {
		if t := strings.TrimSpace(c.GetHeader("X-Tenant-ID")); t != "" {
			tenantID = t
		}
		if u := strings.TrimSpace(c.GetHeader("X-User-ID")); u != "" {
			userID = u
		}
	}
	return tenantID, userID, true
}

func (h *bffHandler) getPushConfig(c *gin.Context) {
	if h.deps.Push == nil {
		ginmw.RespondError(c, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "push service unavailable")
		return
	}
	ginmw.RespondSuccess(c, h.deps.Push.Config())
}

func (h *bffHandler) listPushDevices(c *gin.Context) {
	if h.deps.Push == nil {
		ginmw.RespondError(c, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "push service unavailable")
		return
	}
	tenantID, userID, ok := h.resolvePushIdentity(c)
	if !ok {
		return
	}
	devices, err := h.deps.Push.ListDevices(c.Request.Context(), tenantID, userID)
	if err != nil {
		respondDomainError(c, err)
		return
	}
	ginmw.RespondSuccess(c, gin.H{"devices": devices})
}

func (h *bffHandler) registerPushDevice(c *gin.Context) {
	if h.deps.Push == nil {
		ginmw.RespondError(c, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "push service unavailable")
		return
	}
	var req domain.RegisterPushDeviceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginmw.RespondErrorWithDetail(c, http.StatusBadRequest, "VALIDATION_ERROR", "invalid push device payload", err.Error())
		return
	}
	tenantID, userID, ok := h.resolvePushIdentity(c)
	if !ok {
		return
	}
	rec, err := h.deps.Push.RegisterDevice(c.Request.Context(), tenantID, userID, req)
	if err != nil {
		respondDomainError(c, err)
		return
	}
	ginmw.RespondSuccess(c, rec)
}

func (h *bffHandler) revokePushDevice(c *gin.Context) {
	if h.deps.Push == nil {
		ginmw.RespondError(c, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "push service unavailable")
		return
	}
	tenantID, userID, ok := h.resolvePushIdentity(c)
	if !ok {
		return
	}
	deviceID := c.Param("deviceId")
	if err := h.deps.Push.RevokeDevice(c.Request.Context(), tenantID, userID, deviceID); err != nil {
		respondDomainError(c, err)
		return
	}
	ginmw.RespondSuccess(c, gin.H{"revoked": true, "device_id": deviceID})
}

func (h *bffHandler) getPushPreferences(c *gin.Context) {
	if h.deps.Push == nil {
		ginmw.RespondError(c, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "push service unavailable")
		return
	}
	tenantID, userID, ok := h.resolvePushIdentity(c)
	if !ok {
		return
	}
	prefs, err := h.deps.Push.GetPreferences(c.Request.Context(), tenantID, userID)
	if err != nil {
		respondDomainError(c, err)
		return
	}
	ginmw.RespondSuccess(c, prefs)
}

func (h *bffHandler) updatePushPreferences(c *gin.Context) {
	if h.deps.Push == nil {
		ginmw.RespondError(c, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "push service unavailable")
		return
	}
	var req domain.UpdatePushPreferencesRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginmw.RespondErrorWithDetail(c, http.StatusBadRequest, "VALIDATION_ERROR", "invalid push preferences payload", err.Error())
		return
	}
	tenantID, userID, ok := h.resolvePushIdentity(c)
	if !ok {
		return
	}
	prefs, err := h.deps.Push.UpdatePreferences(c.Request.Context(), tenantID, userID, req)
	if err != nil {
		respondDomainError(c, err)
		return
	}
	ginmw.RespondSuccess(c, prefs)
}

func (h *bffHandler) listNotifications(c *gin.Context) {
	if h.deps.Push == nil {
		ginmw.RespondError(c, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "push service unavailable")
		return
	}
	tenantID, userID, ok := h.resolvePushIdentity(c)
	if !ok {
		return
	}
	unreadOnly := strings.EqualFold(strings.TrimSpace(c.Query("unread_only")), "true")
	limit := 50
	if rawLimit := strings.TrimSpace(c.Query("limit")); rawLimit != "" {
		if parsed, err := strconv.Atoi(rawLimit); err == nil && parsed > 0 {
			if parsed > pushstore.DefaultMaxInboxPerUser {
				parsed = pushstore.DefaultMaxInboxPerUser
			}
			limit = parsed
		}
	}
	inbox, err := h.deps.Push.ListInbox(c.Request.Context(), tenantID, userID, unreadOnly, limit)
	if err != nil {
		respondDomainError(c, err)
		return
	}
	ginmw.RespondSuccess(c, inbox)
}

func (h *bffHandler) markNotificationsRead(c *gin.Context) {
	if h.deps.Push == nil {
		ginmw.RespondError(c, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "push service unavailable")
		return
	}
	var req domain.MarkNotificationsReadRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginmw.RespondErrorWithDetail(c, http.StatusBadRequest, "VALIDATION_ERROR", "invalid mark-read payload", err.Error())
		return
	}
	tenantID, userID, ok := h.resolvePushIdentity(c)
	if !ok {
		return
	}
	res, err := h.deps.Push.MarkRead(c.Request.Context(), tenantID, userID, req)
	if err != nil {
		respondDomainError(c, err)
		return
	}
	ginmw.RespondSuccess(c, res)
}

func (h *bffHandler) recordPushReceipt(c *gin.Context) {
	if h.deps.Push == nil {
		ginmw.RespondError(c, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "push service unavailable")
		return
	}
	var req domain.PushReceiptRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginmw.RespondErrorWithDetail(c, http.StatusBadRequest, "VALIDATION_ERROR", "invalid push receipt payload", err.Error())
		return
	}
	tenantID, userID, ok := h.resolvePushIdentity(c)
	if !ok {
		return
	}
	rec, err := h.deps.Push.RecordReceipt(c.Request.Context(), tenantID, userID, req)
	if err != nil {
		respondDomainError(c, err)
		return
	}
	ginmw.RespondSuccess(c, rec)
}

func (h *bffHandler) sendTestPush(c *gin.Context) {
	if h.deps.Push == nil {
		ginmw.RespondError(c, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "push service unavailable")
		return
	}
	// A test push reaches real devices, so it needs a signed identity unless
	// header identity was enabled explicitly for a local demo.
	if ginmw.GetClaims(c) == nil && !h.deps.AllowHeaderIdentity {
		ginmw.RespondError(c, http.StatusForbidden, "FORBIDDEN", "test push requires JWT authentication (set JWT_SECRET)")
		return
	}
	var req domain.SendNotificationRequest
	if !bindOptionalJSON(c, &req, "invalid test push payload") {
		return
	}
	if strings.TrimSpace(req.Title) == "" {
		req.Title = "Abeta Test Notification"
	}
	if strings.TrimSpace(req.Body) == "" {
		req.Body = "Push and live inbox delivery are connected."
	}
	if strings.TrimSpace(req.Category) == "" {
		req.Category = "orders"
	}
	tenantID, userID, ok := h.resolvePushIdentity(c)
	if !ok {
		return
	}
	summary, err := h.deps.Push.SendNotification(c.Request.Context(), tenantID, userID, req)
	if err != nil {
		respondDomainError(c, err)
		return
	}
	ginmw.RespondSuccess(c, summary)
}

func (h *bffHandler) streamNotifications(c *gin.Context) {
	if h.deps.Push == nil || h.deps.NotificationHub == nil {
		ginmw.RespondError(c, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "notification stream unavailable")
		return
	}

	tenantID, userID, ok := h.resolvePushIdentity(c)
	if !ok {
		return
	}
	sub, err := h.deps.NotificationHub.Subscribe(pushstore.StreamKey(tenantID, userID))
	if err != nil {
		if errors.Is(err, sse.ErrTooManyStreams) {
			ginmw.RespondError(c, http.StatusTooManyRequests, "TOO_MANY_STREAMS", "too many concurrent notification streams for user")
			return
		}
		ginmw.RespondError(c, http.StatusServiceUnavailable, "STREAM_UNAVAILABLE", "notification stream hub unavailable")
		return
	}
	defer h.deps.NotificationHub.Unsubscribe(sub)

	// Clear per-request write deadline so long-lived SSE connections are not terminated by http.Server.WriteTimeout.
	rc := http.NewResponseController(c.Writer)
	_ = rc.SetWriteDeadline(time.Time{})

	stream, err := sse.NewStream(
		c.Writer,
		c.Request,
		sse.WithHeartbeat(25*time.Second),
		sse.WithRetry(3*time.Second),
	)
	if err != nil {
		ginmw.RespondError(c, http.StatusInternalServerError, "STREAMING_UNSUPPORTED", err.Error())
		return
	}
	defer func() { _ = stream.Close() }()

	// Replay missed notifications if the client reconnected with Last-Event-ID.
	if !h.replayMissedNotifications(c, stream, tenantID, userID) {
		return
	}

	// Emit an initial connected frame carrying current unread_count for immediate bell badge hydration.
	if inbox, listErr := h.deps.Push.ListInbox(c.Request.Context(), tenantID, userID, false, 1); listErr == nil {
		if sendErr := stream.SendJSON("connected", gin.H{
			"tenant_id":    tenantID,
			"user_id":      userID,
			"unread_count": inbox.UnreadCount,
		}); sendErr != nil {
			return
		}
	}

	for {
		select {
		case <-stream.Context().Done():
			return
		case <-sub.Done():
			return
		case ev, ok := <-sub.Events():
			if !ok {
				return
			}
			if sendErr := stream.Send(ev); sendErr != nil {
				return
			}
		}
	}
}

// replayMissedNotifications sends the inbox items after the client's
// Last-Event-ID, if it sent one. It returns false when a send failed and the
// stream should end.
func (h *bffHandler) replayMissedNotifications(c *gin.Context, stream *sse.Stream, tenantID, userID string) bool {
	lastID := stream.LastEventID()
	if lastID == "" {
		return true
	}
	missed, listErr := h.deps.Push.ListInboxSince(c.Request.Context(), tenantID, userID, lastID)
	if listErr != nil {
		return true
	}
	inboxSnapshot, _ := h.deps.Push.ListInbox(c.Request.Context(), tenantID, userID, false, 1)
	for _, item := range missed {
		raw, marshalErr := json.Marshal(struct {
			Item        domain.NotificationInboxItem `json:"item"`
			UnreadCount int                          `json:"unread_count"`
		}{
			Item:        item,
			UnreadCount: inboxSnapshot.UnreadCount,
		})
		if marshalErr != nil {
			continue
		}
		if sendErr := stream.Send(sse.Event{
			ID:    item.EventID,
			Event: "notification",
			Data:  string(raw),
		}); sendErr != nil {
			return false
		}
	}
	return true
}
