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

	// The spec is public (outside the JWT-guarded /api/v1 group), so it stays publicly cacheable.
	engine.GET("/openapi.json", ETagMiddleware(false), func(c *gin.Context) {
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
  <script src="https://cdn.jsdelivr.net/npm/@scalar/api-reference@1.89.0/dist/browser/standalone.js" integrity="sha384-xe2T/vWpnA8/GyHv6E94/qAF/Ajwj9UzVI2Q5fRon0voFzu5RRIIc+3+XDsFp5zB" crossorigin="anonymous"></script>
  <noscript>
    <p>OpenAPI 3.1 schema available at <a href="/openapi.json">/openapi.json</a>.</p>
  </noscript>
</body>
</html>
`
	return []byte(page)
}

func openAPITags() []map[string]any {
	return []map[string]any{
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
	}
}

func mustBuildOpenAPISpec(name string, requireAuth bool) []byte {
	var apiSecurity []map[string][]string
	if requireAuth {
		apiSecurity = []map[string][]string{{"bearerAuth": {}}}
	}

	spec := map[string]any{
		"openapi": openAPIVersion,
		"info": map[string]any{
			"title":       name,
			"version":     "1.5.0",
			"description": "Abeta Multi-Vertical SDUI Domain BFF (v0.7.2) powered by github.com/abeta-dev/kmp/bff@v0.11.3 (kmp v0.10.1, go-libs@v0.24.0, go-app-kit@v0.27.0, 29 Wire Atoms / 31 Compose UI Atoms / 36 ComposedNodeKinds incl. MediaPagerAtom & BoxNode corner alignment, reusable Express Quick-Commerce molecules, deterministic EnsureComponentIDs, batched SDUI Analytics ingestion & live telemetry summary, multi-platform Web Push (RFC 8291/8292 VAPID), FCM HTTP v1 & Direct APNs HTTP/2 (.p8) device registration, preferences, durable Notification Inbox & SSE stream, pooled LGWin=18 Brotli/gzip compression, 23 canonical SDUI snippet types including sticky search_bar, nudge_bar, marquee_strip, order_tracker, server-molded composed_block recipes, custom_slot, and graph_canvas, 18 ActionTypes, 7 ambient MotionLoopEffects, and Free-Delivery threshold FloatingCartSpec docks) across 7 stateful Super-App verticals: Abeta Fresh, Abeta Bites, Abeta Pulse, Abeta Mart, Abeta Spark, Abeta Trade, and Abeta Pay with optional Layout Engine hydration.",
		},
		"servers": []map[string]any{
			{"url": "/", "description": "Current SDUI BFF origin"},
		},
		"tags":  openAPITags(),
		"paths": openAPIPaths(apiSecurity),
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
