package handler

import (
	"encoding/json"
	"html"
	"net/http"

	"github.com/abeta-dev/kmp/bff/pkg/sdui/snippets"
	sduibff "github.com/abeta-dev/sdui-bff"
	"github.com/gin-gonic/gin"
)

const openAPIVersion = "3.1.0"

var canonicalSnippetTypes = []string{
	snippets.SnippetTypeHeader,
	snippets.SnippetTypeBanner,
	snippets.SnippetTypeMetricCard,
	snippets.SnippetTypeCard,
	snippets.SnippetTypeActionRow,
	snippets.SnippetTypeForm,
	snippets.SnippetTypeEmptyState,
	snippets.SnippetTypeDivider,
	snippets.SnippetTypeSpacer,
	snippets.SnippetTypeCarousel,
	snippets.SnippetTypeGrid,
	snippets.SnippetTypeTabs,
	snippets.SnippetTypeAccordion,
	snippets.SnippetTypeProductCard,
	snippets.SnippetTypeSwipeDeck,
	snippets.SnippetTypeSearchBar,
	snippets.SnippetTypeChipGroup,
	snippets.SnippetTypeNudgeBar,
	snippets.SnippetTypeMarqueeStrip,
	snippets.SnippetTypeOrderTracker,
	snippets.SnippetTypeComposedBlock,
	snippets.SnippetTypeCustomSlot,
	snippets.SnippetTypeGraphCanvas,
}

var verticalScreenIDs = []string{
	"fresh-home",
	"store-home",
	"bites-home",
	"bites-restaurant",
	"bites-order-track",
	"pulse-home",
	"pulse-event-detail",
	"mart-home",
	"mart-product-detail",
	"spark-deck",
	"spark-matches",
	"trade-home",
	"trade-supplier",
	"pay-home",
	"pay-transfer",
	"pay-cards",
	"pay-receipt",
}

func registerOpenAPIRoutes(engine *gin.Engine, name string, requireAuth bool) {
	specBytes := mustBuildOpenAPISpec(name, requireAuth)
	docsHTML := buildDocsHTML(name)

	engine.GET("/openapi.json", ETagMiddleware(), func(c *gin.Context) {
		c.Data(http.StatusOK, "application/json; charset=utf-8", specBytes)
	})

	engine.GET("/docs", func(c *gin.Context) {
		c.Header(
			"Content-Security-Policy",
			"default-src 'self'; script-src 'self' https://cdn.jsdelivr.net 'unsafe-inline'; style-src 'self' https://cdn.jsdelivr.net https://fonts.scalar.com 'unsafe-inline'; font-src 'self' https://cdn.jsdelivr.net https://fonts.scalar.com data:; img-src 'self' data: https:; connect-src 'self'; frame-ancestors 'none';",
		)
		c.Data(http.StatusOK, "text/html; charset=utf-8", docsHTML)
	})

	engine.GET("/llms.txt", func(c *gin.Context) {
		c.Data(http.StatusOK, "text/plain; charset=utf-8", sduibff.LLMsTxt)
	})

	engine.GET("/llms-full.txt", func(c *gin.Context) {
		c.Data(http.StatusOK, "text/plain; charset=utf-8", sduibff.LLMsFullTxt)
	})
}

func buildDocsHTML(name string) []byte {
	title := html.EscapeString(name) + " — API Docs"
	page := `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1" />
  <title>` + title + `</title>
  <style>
    body { margin: 0; padding: 0; font-family: system-ui, -apple-system, sans-serif; }
  </style>
</head>
<body>
  <script id="api-reference" data-url="/openapi.json"></script>
  <script src="https://cdn.jsdelivr.net/npm/@scalar/api-reference"></script>
  <noscript>
    <p>OpenAPI 3.1 schema available at <a href="/openapi.json">/openapi.json</a>.</p>
  </noscript>
</body>
</html>
`
	return []byte(page)
}

func mustBuildOpenAPISpec(name string, requireAuth bool) []byte {
	var apiSecurity []map[string][]string
	if requireAuth {
		apiSecurity = []map[string][]string{{"bearerAuth": {}}}
	}

	jsonContent := func(schema map[string]any) map[string]any {
		return map[string]any{"application/json": map[string]any{"schema": schema}}
	}
	ref := func(schemaName string) map[string]any {
		return map[string]any{"$ref": "#/components/schemas/" + schemaName}
	}
	envelope := func(dataSchema map[string]any) map[string]any {
		return map[string]any{
			"type": "object",
			"properties": map[string]any{
				"success": map[string]any{"type": "boolean", "example": true},
				"data":    dataSchema,
			},
			"required": []string{"success"},
		}
	}
	headerParam := func(paramName, desc string) map[string]any {
		return map[string]any{
			"name":        paramName,
			"in":          "header",
			"required":    false,
			"description": desc,
			"schema":      map[string]any{"type": "string"},
		}
	}
	queryParam := func(paramName, desc string) map[string]any {
		return map[string]any{
			"name":        paramName,
			"in":          "query",
			"required":    false,
			"description": desc,
			"schema":      map[string]any{"type": "string"},
		}
	}
	postMutation := func(summary, opID, tag, schemaName string, required bool) map[string]any {
		return map[string]any{
			"post": map[string]any{
				"summary":     summary,
				"operationId": opID,
				"tags":        []string{tag},
				"security":    apiSecurity,
				"requestBody": map[string]any{
					"required": required,
					"content":  jsonContent(ref(schemaName)),
				},
				"responses": map[string]any{
					"200": map[string]any{
						"description": "Mutation accepted with follow_up_actions",
						"content":     jsonContent(envelope(ref("ActionResult"))),
					},
					"400": map[string]any{"description": "Validation error"},
					"404": map[string]any{"description": "Resource not found"},
				},
			},
		}
	}

	etagHeader := map[string]any{
		"description": "SHA-256 content entity tag",
		"schema":      map[string]any{"type": "string"},
	}
	cacheHeader := map[string]any{
		"description": "HTTP cache policy",
		"schema":      map[string]any{"type": "string", "example": defaultCacheControl},
	}
	sourceHeader := map[string]any{
		"description": "Screen resolution source (layout-engine, standalone, or standalone-fallback)",
		"schema":      map[string]any{"type": "string", "enum": []string{"layout-engine", "standalone", "standalone-fallback"}},
	}

	spec := map[string]any{
		"openapi": openAPIVersion,
		"info": map[string]any{
			"title":       name,
			"version":     "1.5.0",
			"description": "Abeta Multi-Vertical SDUI Domain BFF (v0.7.0) powered by github.com/abeta-dev/kmp/bff@v0.11.3 (kmp v0.10.1, go-libs@v0.10.0, go-app-kit@v0.12.0, 29 Wire Atoms / 31 Compose UI Atoms / 36 ComposedNodeKinds incl. MediaPagerAtom & BoxNode corner alignment, reusable Express Quick-Commerce molecules, deterministic EnsureComponentIDs, batched SDUI Analytics ingestion & live telemetry summary, multi-platform Web Push (RFC 8291/8292 VAPID), FCM HTTP v1 & Direct APNs HTTP/2 (.p8) device registration, preferences, durable Notification Inbox & SSE stream, pooled LGWin=18 Brotli/gzip compression, 23 canonical SDUI snippet types including sticky search_bar, nudge_bar, marquee_strip, order_tracker, server-molded composed_block recipes, custom_slot, and graph_canvas, 18 ActionTypes, 7 ambient MotionLoopEffects, and Free-Delivery threshold FloatingCartSpec docks) across 7 stateful Super-App verticals: Abeta Fresh, Abeta Bites, Abeta Pulse, Abeta Mart, Abeta Spark, Abeta Trade, and Abeta Pay with optional Layout Engine hydration.",
		},
		"servers": []map[string]any{
			{"url": "/", "description": "Current SDUI BFF origin"},
		},
		"tags": []map[string]any{
			{"name": "Operations", "description": "Liveness and readiness probes"},
			{"name": "Documentation", "description": "OpenAPI 3.1 spec, Scalar UI, and llmstxt.org AI-agent documentation"},
			{"name": "Discovery", "description": "Super-App catalog and SDUI screen composition"},
			{"name": "Actions", "description": "Generic SDUI action execution"},
			{"name": "Analytics", "description": "Batched SDUI client analytics ingestion and live telemetry summary"},
			{"name": "Push & Notifications", "description": "Multi-platform Web Push (RFC 8291/8292 VAPID), FCM HTTP v1 device registry, user preferences, durable notification inbox, and live SSE stream"},
			{"name": "Abeta Fresh", "description": "8-minute quick-commerce grocery express checkout"},
			{"name": "Abeta Bites", "description": "Food delivery orders and live prep tracking"},
			{"name": "Abeta Pulse", "description": "Live events, cinema, comedy, and dining bookings"},
			{"name": "Abeta Mart", "description": "Multi-category marketplace orders"},
			{"name": "Abeta Spark", "description": "Swipe discovery deck and live match persistence"},
			{"name": "Abeta Trade", "description": "B2B wholesale supplier sourcing and RFQ submissions"},
			{"name": "Abeta Pay", "description": "Zero-fee P2P wallet transfers, smart metal card controls, and settlement receipts"},
		},
		"paths": map[string]any{
			"/healthz": map[string]any{
				"get": map[string]any{
					"summary":     "Liveness probe",
					"operationId": "getHealthz",
					"tags":        []string{"Operations"},
					"responses": map[string]any{
						"200": map[string]any{"description": "Service is healthy", "content": jsonContent(map[string]any{"type": "object"})},
					},
				},
			},
			"/readyz": map[string]any{
				"get": map[string]any{
					"summary":     "Readiness probe with Layout Engine connectivity status",
					"operationId": "getReadyz",
					"tags":        []string{"Operations"},
					"responses": map[string]any{
						"200": map[string]any{"description": "Service is ready", "content": jsonContent(map[string]any{"type": "object"})},
					},
				},
			},
			"/openapi.json": map[string]any{
				"get": map[string]any{
					"summary":     "OpenAPI 3.1 JSON specification",
					"operationId": "getOpenAPI",
					"tags":        []string{"Documentation"},
					"responses": map[string]any{
						"200": map[string]any{"description": "OpenAPI 3.1 JSON", "content": jsonContent(map[string]any{"type": "object"})},
					},
				},
			},
			"/docs": map[string]any{
				"get": map[string]any{
					"summary":     "Scalar interactive API documentation UI",
					"operationId": "getDocs",
					"tags":        []string{"Documentation"},
					"responses": map[string]any{
						"200": map[string]any{
							"description": "Scalar HTML documentation",
							"content":     map[string]any{"text/html": map[string]any{"schema": map[string]any{"type": "string"}}},
						},
					},
				},
			},
			"/llms.txt": map[string]any{
				"get": map[string]any{
					"summary":     "llmstxt.org AI-agent index",
					"operationId": "getLLMsTxt",
					"tags":        []string{"Documentation"},
					"responses": map[string]any{
						"200": map[string]any{
							"description": "Plain-text llmstxt.org Markdown index",
							"content":     map[string]any{"text/plain": map[string]any{"schema": map[string]any{"type": "string"}}},
						},
					},
				},
			},
			"/llms-full.txt": map[string]any{
				"get": map[string]any{
					"summary":     "Complete single-file LLM architecture and API reference",
					"operationId": "getLLMsFullTxt",
					"tags":        []string{"Documentation"},
					"responses": map[string]any{
						"200": map[string]any{
							"description": "Plain-text full LLM reference",
							"content":     map[string]any{"text/plain": map[string]any{"schema": map[string]any{"type": "string"}}},
						},
					},
				},
			},
			"/api/v1/apps": map[string]any{
				"get": map[string]any{
					"summary":     "List all 7 Super-App verticals",
					"operationId": "listApps",
					"tags":        []string{"Discovery"},
					"security":    apiSecurity,
					"parameters":  []map[string]any{headerParam("If-None-Match", "Conditional ETag header")},
					"responses": map[string]any{
						"200": map[string]any{
							"description": "Registered Super-App descriptors",
							"headers":     map[string]any{"ETag": etagHeader, "Cache-Control": cacheHeader},
							"content": jsonContent(envelope(map[string]any{
								"type": "object",
								"properties": map[string]any{
									"apps": map[string]any{"type": "array", "items": ref("AppDescriptor")},
								},
							})),
						},
						"304": map[string]any{"description": "Not Modified"},
					},
				},
			},
			"/api/v1/screens": map[string]any{
				"get": map[string]any{
					"summary":     "List all discoverable SDUI screen routes across all 7 verticals",
					"operationId": "listScreens",
					"tags":        []string{"Discovery"},
					"security":    apiSecurity,
					"parameters":  []map[string]any{headerParam("If-None-Match", "Conditional ETag header")},
					"responses": map[string]any{
						"200": map[string]any{
							"description": "Screen summary catalog",
							"headers":     map[string]any{"ETag": etagHeader, "Cache-Control": cacheHeader},
							"content": jsonContent(envelope(map[string]any{
								"type": "object",
								"properties": map[string]any{
									"screens": map[string]any{"type": "array", "items": ref("ScreenSummary")},
								},
							})),
						},
						"304": map[string]any{"description": "Not Modified"},
					},
				},
			},
			"/api/v1/screens/{screenId}": map[string]any{
				"get": map[string]any{
					"summary":     "Resolve and render an SDUI screen payload",
					"operationId": "getScreen",
					"tags":        []string{"Discovery"},
					"security":    apiSecurity,
					"parameters": []map[string]any{
						{
							"name":        "screenId",
							"in":          "path",
							"required":    true,
							"description": "Vertical or Layout Engine screen identifier",
							"schema":      map[string]any{"type": "string", "enum": verticalScreenIDs},
						},
						queryParam("q", "Live search query"),
						queryParam("filter", "Category or facet filter"),
						queryParam("city", "Target city override"),
						queryParam("id", "Entity identifier for detail screens"),
						queryParam("cursor", "Pagination cursor"),
						headerParam("X-Tenant-ID", "Explicit Layout Engine tenant override"),
						headerParam("X-Platform", "Client platform (android, ios, macos, jvm, web)"),
						headerParam("X-City", "Client city header"),
						headerParam("X-User-Segment", "User targeting segment"),
						headerParam("X-Window-Class", "Adaptive window width class (compact, medium, expanded)"),
						headerParam("If-None-Match", "Conditional ETag header"),
					},
					"responses": map[string]any{
						"200": map[string]any{
							"description": "SDUI v1 PageResponse envelope",
							"headers": map[string]any{
								"ETag":          etagHeader,
								"Cache-Control": cacheHeader,
								"X-SDUI-Source": sourceHeader,
							},
							"content": jsonContent(envelope(ref("PageResponse"))),
						},
						"304": map[string]any{"description": "Not Modified"},
						"404": map[string]any{"description": "Screen not found"},
					},
				},
			},
			"/api/v1/actions/execute": postMutation("Execute a generic SDUI action", "executeAction", "Actions", "ActionExecuteRequest", true),
			"/api/v1/analytics/events": map[string]any{
				"post": map[string]any{
					"summary":     "Ingest batched SDUI client analytics events",
					"operationId": "ingestAnalyticsEvents",
					"tags":        []string{"Analytics"},
					"security":    apiSecurity,
					"requestBody": map[string]any{
						"required": true,
						"content":  jsonContent(ref("AnalyticsBatchRequest")),
					},
					"responses": map[string]any{
						"200": map[string]any{
							"description": "Analytics batch ingestion receipt",
							"content":     jsonContent(envelope(ref("AnalyticsIngestResponse"))),
						},
						"400": map[string]any{"description": "Validation error"},
					},
				},
			},
			"/api/v1/analytics/summary": map[string]any{
				"get": map[string]any{
					"summary":     "Fetch live aggregated SDUI analytics telemetry summary",
					"operationId": "getAnalyticsSummary",
					"tags":        []string{"Analytics"},
					"security":    apiSecurity,
					"responses": map[string]any{
						"200": map[string]any{
							"description": "Aggregated counters and bounded 100-event recent ring snapshot",
							"content":     jsonContent(envelope(ref("AnalyticsSummary"))),
						},
					},
				},
			},
			"/api/v1/push/config": map[string]any{
				"get": map[string]any{
					"summary":     "Fetch public VAPID key and enabled push/inbox capabilities",
					"operationId": "getPushConfig",
					"tags":        []string{"Push & Notifications"},
					"security":    apiSecurity,
					"responses": map[string]any{
						"200": map[string]any{
							"description": "Push transport capabilities and VAPID public key",
							"content":     jsonContent(envelope(ref("PushConfigResponse"))),
						},
					},
				},
			},
			"/api/v1/push/devices": map[string]any{
				"get": map[string]any{
					"summary":     "List active registered push devices for the current user (keys redacted)",
					"operationId": "listPushDevices",
					"tags":        []string{"Push & Notifications"},
					"security":    apiSecurity,
					"responses": map[string]any{
						"200": map[string]any{
							"description": "Sanitized list of registered push devices",
							"content": jsonContent(envelope(map[string]any{
								"type": "object",
								"properties": map[string]any{
									"devices": map[string]any{"type": "array", "items": ref("PushDeviceRecord")},
								},
							})),
						},
					},
				},
				"put": map[string]any{
					"summary":     "Idempotently register or refresh a Web Push / FCM / APNs device",
					"operationId": "registerPushDevice",
					"tags":        []string{"Push & Notifications"},
					"security":    apiSecurity,
					"requestBody": map[string]any{
						"required": true,
						"content":  jsonContent(ref("RegisterPushDeviceRequest")),
					},
					"responses": map[string]any{
						"200": map[string]any{
							"description": "Registered push device metadata",
							"content":     jsonContent(envelope(ref("PushDeviceRecord"))),
						},
						"400": map[string]any{"description": "Validation or SSRF endpoint error"},
					},
				},
			},
			"/api/v1/push/devices/{deviceId}": map[string]any{
				"delete": map[string]any{
					"summary":     "Revoke a registered push device on logout or opt-out",
					"operationId": "revokePushDevice",
					"tags":        []string{"Push & Notifications"},
					"security":    apiSecurity,
					"parameters": []map[string]any{
						{"name": "deviceId", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
					},
					"responses": map[string]any{
						"200": map[string]any{"description": "Device revoked"},
						"404": map[string]any{"description": "Device not found"},
					},
				},
			},
			"/api/v1/push/preferences": map[string]any{
				"get": map[string]any{
					"summary":     "Get user notification category toggles and quiet-hours window",
					"operationId": "getPushPreferences",
					"tags":        []string{"Push & Notifications"},
					"security":    apiSecurity,
					"responses": map[string]any{
						"200": map[string]any{
							"description": "User push preferences",
							"content":     jsonContent(envelope(ref("PushPreferences"))),
						},
					},
				},
				"patch": map[string]any{
					"summary":     "Update user notification categories and quiet-hours window",
					"operationId": "updatePushPreferences",
					"tags":        []string{"Push & Notifications"},
					"security":    apiSecurity,
					"requestBody": map[string]any{
						"required": true,
						"content":  jsonContent(ref("UpdatePushPreferencesRequest")),
					},
					"responses": map[string]any{
						"200": map[string]any{
							"description": "Updated push preferences",
							"content":     jsonContent(envelope(ref("PushPreferences"))),
						},
						"400": map[string]any{"description": "Invalid quiet-hours or timezone"},
					},
				},
			},
			"/api/v1/push/receipts": map[string]any{
				"post": map[string]any{
					"summary":     "Record delivered, clicked, or dismissed client push receipts",
					"operationId": "recordPushReceipt",
					"tags":        []string{"Push & Notifications"},
					"security":    apiSecurity,
					"requestBody": map[string]any{
						"required": true,
						"content":  jsonContent(ref("PushReceiptRequest")),
					},
					"responses": map[string]any{
						"200": map[string]any{"description": "Receipt recorded"},
						"400": map[string]any{"description": "Validation error"},
					},
				},
			},
			"/api/v1/push/test": map[string]any{
				"post": map[string]any{
					"summary":     "Dispatch a test notification across durable inbox, SSE stream, and active push devices",
					"operationId": "sendTestPush",
					"tags":        []string{"Push & Notifications"},
					"security":    apiSecurity,
					"requestBody": map[string]any{
						"required": false,
						"content":  jsonContent(ref("SendNotificationRequest")),
					},
					"responses": map[string]any{
						"200": map[string]any{
							"description": "Notification persisted, streamed, and dispatched",
							"content":     jsonContent(envelope(ref("PushDispatchSummary"))),
						},
						"400": map[string]any{"description": "Validation error"},
					},
				},
			},
			"/api/v1/notifications": map[string]any{
				"get": map[string]any{
					"summary":     "List durable notification inbox items and unread badge count",
					"operationId": "listNotifications",
					"tags":        []string{"Push & Notifications"},
					"security":    apiSecurity,
					"parameters": []map[string]any{
						queryParam("unread_only", "Filter to unread items only (true|false)"),
						queryParam("limit", "Maximum items to return (default 50)"),
					},
					"responses": map[string]any{
						"200": map[string]any{
							"description": "Durable notification inbox list",
							"content":     jsonContent(envelope(ref("NotificationInboxList"))),
						},
					},
				},
			},
			"/api/v1/notifications/read": map[string]any{
				"post": map[string]any{
					"summary":     "Mark specific notification IDs or all notifications as read",
					"operationId": "markNotificationsRead",
					"tags":        []string{"Push & Notifications"},
					"security":    apiSecurity,
					"requestBody": map[string]any{
						"required": true,
						"content":  jsonContent(ref("MarkNotificationsReadRequest")),
					},
					"responses": map[string]any{
						"200": map[string]any{"description": "Updated read count and remaining unread count"},
						"400": map[string]any{"description": "Validation error"},
					},
				},
			},
			"/api/v1/notifications/stream": map[string]any{
				"get": map[string]any{
					"summary":     "Open a live Server-Sent Events (SSE) notification stream with Last-Event-ID replay",
					"operationId": "streamNotifications",
					"tags":        []string{"Push & Notifications"},
					"security":    apiSecurity,
					"parameters": []map[string]any{
						headerParam("Last-Event-ID", "Resume missed notifications after this event ID"),
					},
					"responses": map[string]any{
						"200": map[string]any{
							"description": "Server-Sent Events stream (connected, notification, inbox_read)",
							"content":     map[string]any{"text/event-stream": map[string]any{"schema": map[string]any{"type": "string"}}},
						},
					},
				},
			},
			"/api/v1/orders/express":       postMutation("Place an Abeta Fresh express order (compat route)", "placeExpressOrderCompat", "Abeta Fresh", "ExpressOrderRequest", false),
			"/api/v1/fresh/orders/express": postMutation("Place an Abeta Fresh 8-minute express order", "placeFreshExpressOrder", "Abeta Fresh", "ExpressOrderRequest", false),
			"/api/v1/bites/orders":         postMutation("Place an Abeta Bites food delivery order", "placeFoodOrder", "Abeta Bites", "ExpressOrderRequest", false),
			"/api/v1/pulse/bookings":       postMutation("Book Abeta Pulse event or cinema tickets", "bookPulseTickets", "Abeta Pulse", "BookingRequest", true),
			"/api/v1/mart/orders":          postMutation("Place an Abeta Mart marketplace order", "placeMartOrder", "Abeta Mart", "ExpressOrderRequest", false),
			"/api/v1/spark/swipe":          postMutation("Record an Abeta Spark swipe decision", "recordSparkSwipe", "Abeta Spark", "SwipeRequest", true),
			"/api/v1/trade/rfq":            postMutation("Submit an Abeta Trade B2B Request For Quotation", "submitTradeRFQ", "Abeta Trade", "RFQRequest", true),
			"/api/v1/pay/transfers":        postMutation("Execute an Abeta Pay instant or scheduled P2P transfer", "executePayTransfer", "Abeta Pay", "TransferRequest", false),
			"/api/v1/pay/cards/controls":   postMutation("Update Abeta Pay smart metal card security & spend limit controls", "updatePayCardControls", "Abeta Pay", "CardControlRequest", false),
		},
		"components": map[string]any{
			"securitySchemes": map[string]any{
				"bearerAuth": map[string]any{
					"type":         "http",
					"scheme":       "bearer",
					"bearerFormat": "JWT",
				},
			},
			"schemas": openAPISchemas(),
		},
	}

	raw, err := json.Marshal(spec)
	if err != nil {
		panic(err)
	}
	return raw
}

func openAPISchemas() map[string]any {
	return map[string]any{
		"AppDescriptor": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"id":           map[string]any{"type": "string"},
				"name":         map[string]any{"type": "string"},
				"tagline":      map[string]any{"type": "string"},
				"category":     map[string]any{"type": "string"},
				"tenant_id":    map[string]any{"type": "string"},
				"entry_screen": map[string]any{"type": "string"},
				"theme_preset": map[string]any{"type": "string"},
				"screens":      map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
			},
		},
		"ScreenSummary": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"screen_id":   map[string]any{"type": "string"},
				"title":       map[string]any{"type": "string"},
				"vertical":    map[string]any{"type": "string"},
				"description": map[string]any{"type": "string"},
			},
		},
		"PageResponse": map[string]any{
			"type":        "object",
			"description": "Typed v1 SDUI PageResponse from github.com/abeta-dev/kmp/bff@v0.11.3 (29 Wire Atoms / 31 Compose UI Atoms / 36 ComposedNodeKinds, 23 canonical snippet types incl. custom_slot & graph_canvas with sticky support, deterministic EnsureComponentIDs, adaptive_layout, floating_cart with free-delivery threshold nudges, and string-only tracking)",
			"properties": map[string]any{
				"page_id": map[string]any{"type": "string"},
				"title":   map[string]any{"type": "string"},
				"snippets": map[string]any{
					"type": "array",
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"snippet_id":   map[string]any{"type": "string"},
							"snippet_type": map[string]any{"type": "string", "enum": canonicalSnippetTypes},
							"sticky":       map[string]any{"type": "boolean"},
							"data":         map[string]any{"type": "object", "additionalProperties": true},
						},
					},
				},
				"floating_cart": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"label":                         map[string]any{"type": "string"},
						"free_delivery_threshold_cents": map[string]any{"type": "integer"},
						"nudge_prefix":                  map[string]any{"type": "string"},
						"unlocked_label":                map[string]any{"type": "string"},
					},
				},
				"adaptive_layout": map[string]any{"type": "object", "additionalProperties": true},
				"tracking":        map[string]any{"type": "object", "additionalProperties": true},
			},
		},
		"ActionExecuteRequest": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"action_id":   map[string]any{"type": "string"},
				"action_type": map[string]any{"type": "string", "example": "track_event"},
				"payload":     map[string]any{"type": "object", "additionalProperties": true},
			},
			"required": []string{"action_type"},
		},
		"ActionResult": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"status":            map[string]any{"type": "string"},
				"message":           map[string]any{"type": "string"},
				"follow_up_actions": map[string]any{"type": "array", "items": map[string]any{"type": "object"}},
				"data":              map[string]any{"type": "object", "additionalProperties": true},
			},
		},
		"ExpressOrderRequest": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"vertical":   map[string]any{"type": "string"},
				"items":      map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "integer"}},
				"address":    map[string]any{"type": "string"},
				"coupon":     map[string]any{"type": "string"},
				"payment":    map[string]any{"type": "string"},
				"notes":      map[string]any{"type": "string"},
				"item_count": map[string]any{"type": "integer"},
				"total_usd":  map[string]any{"type": "number"},
			},
		},
		"BookingRequest": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"event_id":   map[string]any{"type": "string"},
				"event_name": map[string]any{"type": "string"},
				"seat_tier":  map[string]any{"type": "string"},
				"quantity":   map[string]any{"type": "integer"},
				"city":       map[string]any{"type": "string"},
			},
		},
		"SwipeRequest": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"profile_id": map[string]any{"type": "string"},
				"direction":  map[string]any{"type": "string", "enum": []string{"like", "nope", "super_like", "undo", "reset"}},
			},
			"required": []string{"direction"},
		},
		"RFQRequest": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"supplier_id":   map[string]any{"type": "string"},
				"product_name":  map[string]any{"type": "string"},
				"quantity":      map[string]any{"type": "integer"},
				"company_name":  map[string]any{"type": "string"},
				"contact_email": map[string]any{"type": "string"},
				"delivery_city": map[string]any{"type": "string"},
				"notes":         map[string]any{"type": "string"},
			},
			"required": []string{"company_name", "contact_email", "quantity"},
		},
		"TransferRequest": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"recipient":      map[string]any{"type": "string", "example": "@maya.chen"},
				"amount_usd":     map[string]any{"type": "number", "example": 125.00},
				"amount_cents":   map[string]any{"type": "integer", "example": 12500},
				"currency":       map[string]any{"type": "string", "example": "USD"},
				"speed":          map[string]any{"type": "string", "enum": []string{"instant", "scheduled", "autopay"}},
				"funding_source": map[string]any{"type": "string", "enum": []string{"checking", "cashback_wallet", "reserve"}},
				"pin":            map[string]any{"type": "string", "example": "4829"},
				"memo":           map[string]any{"type": "string"},
			},
		},
		"CardControlRequest": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"card_id":         map[string]any{"type": "string", "example": "metal_4092"},
				"frozen":          map[string]any{"type": "boolean"},
				"international":   map[string]any{"type": "boolean"},
				"contactless":     map[string]any{"type": "boolean"},
				"spend_limit_usd": map[string]any{"type": "number", "example": 5000},
			},
		},
		"AnalyticsEvent": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"event_id":           map[string]any{"type": "string"},
				"event_name":         map[string]any{"type": "string", "example": "node_impression"},
				"category":           map[string]any{"type": "string", "example": "impression"},
				"page_id":            map[string]any{"type": "string", "example": "fresh-home"},
				"snippet_id":         map[string]any{"type": "string"},
				"component_id":       map[string]any{"type": "string", "example": "tile_avocados"},
				"action_id":          map[string]any{"type": "string"},
				"action_type":        map[string]any{"type": "string"},
				"timestamp_epoch_ms": map[string]any{"type": "integer"},
				"properties":         map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}},
			},
			"required": []string{"event_name"},
		},
		"AnalyticsBatchRequest": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"session_id":  map[string]any{"type": "string"},
				"user_id":     map[string]any{"type": "string"},
				"platform":    map[string]any{"type": "string", "example": "ios"},
				"app_version": map[string]any{"type": "string", "example": "0.10.1"},
				"events":      map[string]any{"type": "array", "items": map[string]any{"$ref": "#/components/schemas/AnalyticsEvent"}},
			},
			"required": []string{"events"},
		},
		"AnalyticsIngestResponse": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"accepted":                  map[string]any{"type": "integer"},
				"dropped":                   map[string]any{"type": "integer"},
				"server_timestamp_epoch_ms": map[string]any{"type": "integer"},
			},
			"required": []string{"accepted", "dropped", "server_timestamp_epoch_ms"},
		},
		"AnalyticsSummary": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"total_events":    map[string]any{"type": "integer"},
				"by_event_name":   map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "integer"}},
				"by_category":     map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "integer"}},
				"by_page_id":      map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "integer"}},
				"by_component_id": map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "integer"}},
				"recent_events":   map[string]any{"type": "array", "items": map[string]any{"$ref": "#/components/schemas/AnalyticsEvent"}},
			},
			"required": []string{"total_events", "by_event_name", "by_category", "by_page_id", "by_component_id", "recent_events"},
		},
		"PushConfigResponse": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"vapid_public_key":     map[string]any{"type": "string"},
				"web_push_enabled":     map[string]any{"type": "boolean"},
				"fcm_enabled":          map[string]any{"type": "boolean"},
				"inbox_sse_url":        map[string]any{"type": "string", "example": "/api/v1/notifications/stream"},
				"supported_transports": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"categories":           map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
			},
		},
		"RegisterPushDeviceRequest": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"device_id": map[string]any{"type": "string"},
				"platform":  map[string]any{"type": "string", "enum": []string{"web_desktop", "web_android", "web_ios_pwa", "android", "ios", "desktop"}},
				"transport": map[string]any{"type": "string", "enum": []string{"web_vapid", "fcm_web", "fcm_android", "fcm_ios", "apns_ios"}},
				"subscription": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"endpoint": map[string]any{"type": "string"},
						"keys": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"p256dh": map[string]any{"type": "string"},
								"auth":   map[string]any{"type": "string"},
							},
						},
					},
				},
				"token":           map[string]any{"type": "string"},
				"locale":          map[string]any{"type": "string"},
				"timezone":        map[string]any{"type": "string"},
				"app_version":     map[string]any{"type": "string"},
				"consent_version": map[string]any{"type": "string"},
			},
			"required": []string{"device_id", "platform", "transport"},
		},
		"PushDeviceRecord": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"device_id":   map[string]any{"type": "string"},
				"tenant_id":   map[string]any{"type": "string"},
				"user_id":     map[string]any{"type": "string"},
				"platform":    map[string]any{"type": "string"},
				"transport":   map[string]any{"type": "string"},
				"locale":      map[string]any{"type": "string"},
				"timezone":    map[string]any{"type": "string"},
				"app_version": map[string]any{"type": "string"},
				"active":      map[string]any{"type": "boolean"},
			},
		},
		"PushPreferences": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"tenant_id":           map[string]any{"type": "string"},
				"user_id":             map[string]any{"type": "string"},
				"enabled":             map[string]any{"type": "boolean"},
				"timezone":            map[string]any{"type": "string"},
				"quiet_hours_enabled": map[string]any{"type": "boolean"},
				"quiet_hours_start":   map[string]any{"type": "integer"},
				"quiet_hours_end":     map[string]any{"type": "integer"},
				"categories":          map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "boolean"}},
			},
		},
		"UpdatePushPreferencesRequest": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"enabled":             map[string]any{"type": "boolean"},
				"timezone":            map[string]any{"type": "string"},
				"quiet_hours_enabled": map[string]any{"type": "boolean"},
				"quiet_hours_start":   map[string]any{"type": "integer"},
				"quiet_hours_end":     map[string]any{"type": "integer"},
				"categories":          map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "boolean"}},
			},
		},
		"PushReceiptRequest": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"event_id":           map[string]any{"type": "string"},
				"device_id":          map[string]any{"type": "string"},
				"status":             map[string]any{"type": "string", "enum": []string{"delivered", "clicked", "dismissed"}},
				"timestamp_epoch_ms": map[string]any{"type": "integer"},
			},
			"required": []string{"event_id", "device_id", "status"},
		},
		"SendNotificationRequest": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"category":   map[string]any{"type": "string"},
				"priority":   map[string]any{"type": "string", "enum": []string{"LOW", "NORMAL", "HIGH", "CRITICAL"}},
				"title":      map[string]any{"type": "string"},
				"body":       map[string]any{"type": "string"},
				"click_path": map[string]any{"type": "string"},
				"tag":        map[string]any{"type": "string"},
				"data":       map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}},
			},
		},
		"NotificationInboxItem": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"id":         map[string]any{"type": "string"},
				"event_id":   map[string]any{"type": "string"},
				"category":   map[string]any{"type": "string"},
				"priority":   map[string]any{"type": "string"},
				"title":      map[string]any{"type": "string"},
				"body":       map[string]any{"type": "string"},
				"click_path": map[string]any{"type": "string"},
				"read":       map[string]any{"type": "boolean"},
			},
		},
		"NotificationInboxList": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"items":        map[string]any{"type": "array", "items": map[string]any{"$ref": "#/components/schemas/NotificationInboxItem"}},
				"unread_count": map[string]any{"type": "integer"},
				"total":        map[string]any{"type": "integer"},
			},
		},
		"MarkNotificationsReadRequest": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"ids":      map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"mark_all": map[string]any{"type": "boolean"},
			},
		},
		"PushDispatchSummary": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"inbox_item":         map[string]any{"$ref": "#/components/schemas/NotificationInboxItem"},
				"unread_count":       map[string]any{"type": "integer"},
				"stream_subscribers": map[string]any{"type": "integer"},
				"delivery":           map[string]any{"type": "object", "additionalProperties": true},
			},
		},
	}
}
