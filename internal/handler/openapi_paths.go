package handler

func oaJSONContent(schema map[string]any) map[string]any {
	return map[string]any{"application/json": map[string]any{"schema": schema}}
}

func oaRef(schemaName string) map[string]any {
	return map[string]any{"$ref": "#/components/schemas/" + schemaName}
}

func oaEnvelope(dataSchema map[string]any) map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"success": map[string]any{"type": "boolean", "example": true},
			"data":    dataSchema,
		},
		"required": []string{"success"},
	}
}

func oaHeaderParam(paramName, desc string) map[string]any {
	return map[string]any{
		"name":        paramName,
		"in":          "header",
		"required":    false,
		"description": desc,
		"schema":      map[string]any{"type": "string"},
	}
}

func oaQueryParam(paramName, desc string) map[string]any {
	return map[string]any{
		"name":        paramName,
		"in":          "query",
		"required":    false,
		"description": desc,
		"schema":      map[string]any{"type": "string"},
	}
}

func oaPostMutation(apiSecurity []map[string][]string, summary, opID, tag, schemaName string, required bool) map[string]any {
	return map[string]any{
		"post": map[string]any{
			"summary":     summary,
			"operationId": opID,
			"tags":        []string{tag},
			"security":    apiSecurity,
			"requestBody": map[string]any{
				"required": required,
				"content":  oaJSONContent(oaRef(schemaName)),
			},
			"responses": map[string]any{
				"200": map[string]any{
					"description": "Mutation accepted with follow_up_actions",
					"content":     oaJSONContent(oaEnvelope(oaRef("ActionResult"))),
				},
				"400": map[string]any{"description": "Validation error"},
				"404": map[string]any{"description": "Resource not found"},
			},
		},
	}
}

func oaMergeMaps(groups ...map[string]any) map[string]any {
	merged := make(map[string]any)
	for _, g := range groups {
		for k, v := range g {
			merged[k] = v
		}
	}
	return merged
}

func openAPIPaths(apiSecurity []map[string][]string) map[string]any {
	return oaMergeMaps(
		openAPIOpsAndDocsPaths(),
		openAPIDiscoveryPaths(apiSecurity),
		openAPIActionAndAnalyticsPaths(apiSecurity),
		openAPIPushDevicePaths(apiSecurity),
		openAPIPushInboxPaths(apiSecurity),
		openAPIVerticalMutationPaths(apiSecurity),
	)
}

func openAPIOpsAndDocsPaths() map[string]any {
	textResp := func(desc, mime string) map[string]any {
		return map[string]any{
			"description": desc,
			"content":     map[string]any{mime: map[string]any{"schema": map[string]any{"type": "string"}}},
		}
	}
	return map[string]any{
		"/healthz": map[string]any{
			"get": map[string]any{
				"summary":     "Liveness probe",
				"operationId": "getHealthz",
				"tags":        []string{"Operations"},
				"responses":   map[string]any{"200": map[string]any{"description": "Service is healthy", "content": oaJSONContent(map[string]any{"type": "object"})}},
			},
		},
		"/readyz": map[string]any{
			"get": map[string]any{
				"summary":     "Readiness probe with Layout Engine and database connectivity status",
				"operationId": "getReadyz",
				"tags":        []string{"Operations"},
				"responses": map[string]any{
					"200": map[string]any{"description": "Service is ready", "content": oaJSONContent(map[string]any{"type": "object"})},
					"503": map[string]any{"description": "Not ready: a configured layout engine or the Postgres push database can't be reached", "content": oaJSONContent(map[string]any{"type": "object"})},
				},
			},
		},
		"/openapi.json": map[string]any{
			"get": map[string]any{
				"summary":     "OpenAPI 3.1 JSON specification",
				"operationId": "getOpenAPI",
				"tags":        []string{"Documentation"},
				"responses":   map[string]any{"200": map[string]any{"description": "OpenAPI 3.1 JSON", "content": oaJSONContent(map[string]any{"type": "object"})}},
			},
		},
		"/docs": map[string]any{
			"get": map[string]any{
				"summary":     "Scalar interactive API documentation UI",
				"operationId": "getDocs",
				"tags":        []string{"Documentation"},
				"responses":   map[string]any{"200": textResp("Scalar HTML documentation", "text/html")},
			},
		},
		"/llms.txt": map[string]any{
			"get": map[string]any{
				"summary":     "llmstxt.org AI-agent index",
				"operationId": "getLLMsTxt",
				"tags":        []string{"Documentation"},
				"responses":   map[string]any{"200": textResp("Plain-text llmstxt.org Markdown index", "text/plain")},
			},
		},
		"/llms-full.txt": map[string]any{
			"get": map[string]any{
				"summary":     "Complete single-file LLM architecture and API reference",
				"operationId": "getLLMsFullTxt",
				"tags":        []string{"Documentation"},
				"responses":   map[string]any{"200": textResp("Plain-text full LLM reference", "text/plain")},
			},
		},
	}
}

func openAPIDiscoveryPaths(apiSecurity []map[string][]string) map[string]any {
	etagHeader := map[string]any{"description": "SHA-256 content entity tag", "schema": map[string]any{"type": "string"}}
	cacheHeader := map[string]any{"description": "HTTP cache policy", "schema": map[string]any{"type": "string", "example": defaultCacheControl}}
	sourceHeader := map[string]any{
		"description": "Screen resolution source (layout-engine, standalone, or standalone-fallback)",
		"schema":      map[string]any{"type": "string", "enum": []string{"layout-engine", "standalone", "standalone-fallback"}},
	}
	varyHeader := map[string]any{
		"description": "One merged Vary line: Accept-Encoding, the targeting headers (X-City, X-Platform, X-User-Segment, X-Window-Class, X-Tenant-ID) and, with JWT auth, Authorization",
		"schema":      map[string]any{"type": "string"},
	}
	return map[string]any{
		"/api/v1/apps": map[string]any{
			"get": map[string]any{
				"summary":     "List all 7 Super-App verticals",
				"operationId": "listApps",
				"tags":        []string{"Discovery"},
				"security":    apiSecurity,
				"parameters":  []map[string]any{oaHeaderParam("If-None-Match", "Conditional ETag header")},
				"responses": map[string]any{
					"200": map[string]any{
						"description": "Registered Super-App descriptors",
						"headers":     map[string]any{"ETag": etagHeader, "Cache-Control": cacheHeader},
						"content":     oaJSONContent(oaEnvelope(map[string]any{"type": "object", "properties": map[string]any{"apps": map[string]any{"type": "array", "items": oaRef("AppDescriptor")}}})),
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
				"parameters":  []map[string]any{oaHeaderParam("If-None-Match", "Conditional ETag header")},
				"responses": map[string]any{
					"200": map[string]any{
						"description": "Screen summary catalog",
						"headers":     map[string]any{"ETag": etagHeader, "Cache-Control": cacheHeader},
						"content":     oaJSONContent(oaEnvelope(map[string]any{"type": "object", "properties": map[string]any{"screens": map[string]any{"type": "array", "items": oaRef("ScreenSummary")}}})),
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
					{"name": "screenId", "in": "path", "required": true, "description": "Vertical or Layout Engine screen identifier", "schema": map[string]any{"type": "string", "enum": verticalScreenIDs}},
					oaQueryParam("q", "Live search query"),
					oaQueryParam("filter", "Category or facet filter"),
					oaQueryParam("city", "Target city override"),
					oaQueryParam("id", "Entity identifier for detail screens"),
					oaQueryParam("cursor", "Pagination cursor"),
					oaHeaderParam("X-Tenant-ID", "Layout Engine tenant override for unauthenticated requests; ignored whenever a JWT is presented (the tenant_id claim, else the default tenant, is used)"),
					oaHeaderParam("X-Platform", "Client platform (android, ios, macos, jvm, web)"),
					oaHeaderParam("X-City", "Client city header"),
					oaHeaderParam("X-User-Segment", "User targeting segment"),
					oaHeaderParam("X-Window-Class", "Adaptive window width class (compact, medium, expanded)"),
					oaHeaderParam("If-None-Match", "Conditional ETag header"),
				},
				"responses": map[string]any{
					"200": map[string]any{
						"description": "SDUI v1 PageResponse envelope",
						"headers":     map[string]any{"ETag": etagHeader, "Cache-Control": cacheHeader, "X-SDUI-Source": sourceHeader, "Vary": varyHeader},
						"content":     oaJSONContent(oaEnvelope(oaRef("PageResponse"))),
					},
					"304": map[string]any{"description": "Not Modified", "headers": map[string]any{"Vary": varyHeader}},
					"404": map[string]any{"description": "Screen not found"},
					"502": map[string]any{"description": "Layout engine request failed (UPSTREAM_ERROR)"},
				},
			},
		},
	}
}

func openAPIActionAndAnalyticsPaths(apiSecurity []map[string][]string) map[string]any {
	return map[string]any{
		"/api/v1/actions/execute": oaPostMutation(apiSecurity, "Execute a generic SDUI action", "executeAction", "Actions", "ActionExecuteRequest", true),
		"/api/v1/analytics/events": map[string]any{
			"post": map[string]any{
				"summary":     "Ingest batched SDUI client analytics events",
				"operationId": "ingestAnalyticsEvents",
				"tags":        []string{"Analytics"},
				"security":    apiSecurity,
				"requestBody": map[string]any{"required": true, "content": oaJSONContent(oaRef("AnalyticsBatchRequest"))},
				"responses": map[string]any{
					"200": map[string]any{"description": "Analytics batch ingestion receipt", "content": oaJSONContent(oaEnvelope(oaRef("AnalyticsIngestResponse")))},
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
					"200": map[string]any{"description": "Aggregated counters and bounded 100-event recent ring snapshot", "content": oaJSONContent(oaEnvelope(oaRef("AnalyticsSummary")))},
				},
			},
		},
	}
}

func openAPIPushDevicePaths(apiSecurity []map[string][]string) map[string]any {
	pushTags := []string{"Push & Notifications"}
	return map[string]any{
		"/api/v1/push/config": map[string]any{
			"get": map[string]any{
				"summary":     "Fetch public VAPID key and enabled push/inbox capabilities",
				"operationId": "getPushConfig",
				"tags":        pushTags,
				"security":    apiSecurity,
				"responses":   map[string]any{"200": map[string]any{"description": "Push transport capabilities and VAPID public key", "content": oaJSONContent(oaEnvelope(oaRef("PushConfigResponse")))}},
			},
		},
		"/api/v1/push/devices": map[string]any{
			"get": map[string]any{
				"summary":     "List active registered push devices for the current user (keys redacted)",
				"operationId": "listPushDevices",
				"tags":        pushTags,
				"security":    apiSecurity,
				"responses": map[string]any{
					"200": map[string]any{
						"description": "Sanitized list of registered push devices",
						"content":     oaJSONContent(oaEnvelope(map[string]any{"type": "object", "properties": map[string]any{"devices": map[string]any{"type": "array", "items": oaRef("PushDeviceRecord")}}})),
					},
				},
			},
			"put": map[string]any{
				"summary":     "Idempotently register or refresh a Web Push / FCM / APNs device",
				"operationId": "registerPushDevice",
				"tags":        pushTags,
				"security":    apiSecurity,
				"requestBody": map[string]any{"required": true, "content": oaJSONContent(oaRef("RegisterPushDeviceRequest"))},
				"responses": map[string]any{
					"200": map[string]any{"description": "Registered push device metadata", "content": oaJSONContent(oaEnvelope(oaRef("PushDeviceRecord")))},
					"400": map[string]any{"description": "Validation or SSRF endpoint error"},
				},
			},
		},
		"/api/v1/push/devices/{deviceId}": map[string]any{
			"delete": map[string]any{
				"summary":     "Revoke a registered push device on logout or opt-out",
				"operationId": "revokePushDevice",
				"tags":        pushTags,
				"security":    apiSecurity,
				"parameters":  []map[string]any{{"name": "deviceId", "in": "path", "required": true, "schema": map[string]any{"type": "string"}}},
				"responses":   map[string]any{"200": map[string]any{"description": "Device revoked"}, "404": map[string]any{"description": "Device not found"}},
			},
		},
		"/api/v1/push/preferences": map[string]any{
			"get": map[string]any{
				"summary":     "Get user notification category toggles and quiet-hours window",
				"operationId": "getPushPreferences",
				"tags":        pushTags,
				"security":    apiSecurity,
				"responses":   map[string]any{"200": map[string]any{"description": "User push preferences", "content": oaJSONContent(oaEnvelope(oaRef("PushPreferences")))}},
			},
			"patch": map[string]any{
				"summary":     "Update user notification categories and quiet-hours window",
				"operationId": "updatePushPreferences",
				"tags":        pushTags,
				"security":    apiSecurity,
				"requestBody": map[string]any{"required": true, "content": oaJSONContent(oaRef("UpdatePushPreferencesRequest"))},
				"responses": map[string]any{
					"200": map[string]any{"description": "Updated push preferences", "content": oaJSONContent(oaEnvelope(oaRef("PushPreferences")))},
					"400": map[string]any{"description": "Invalid quiet-hours or timezone"},
				},
			},
		},
	}
}

func openAPIPushInboxPaths(apiSecurity []map[string][]string) map[string]any {
	pushTags := []string{"Push & Notifications"}
	return map[string]any{
		"/api/v1/push/receipts": map[string]any{
			"post": map[string]any{
				"summary":     "Record delivered, clicked, or dismissed client push receipts",
				"operationId": "recordPushReceipt",
				"tags":        pushTags,
				"security":    apiSecurity,
				"requestBody": map[string]any{"required": true, "content": oaJSONContent(oaRef("PushReceiptRequest"))},
				"responses":   map[string]any{"200": map[string]any{"description": "Receipt recorded"}, "400": map[string]any{"description": "Validation error"}},
			},
		},
		"/api/v1/push/test": map[string]any{
			"post": map[string]any{
				"summary":     "Dispatch a test notification across durable inbox, SSE stream, and active push devices",
				"operationId": "sendTestPush",
				"tags":        pushTags,
				"security":    apiSecurity,
				"requestBody": map[string]any{"required": false, "content": oaJSONContent(oaRef("SendNotificationRequest"))},
				"responses": map[string]any{
					"200": map[string]any{"description": "Notification persisted, streamed, and dispatched", "content": oaJSONContent(oaEnvelope(oaRef("PushDispatchSummary")))},
					"400": map[string]any{"description": "Validation error"},
					"401": map[string]any{"description": "JWT has neither a subject nor a user_id claim"},
					"403": map[string]any{"description": "No JWT and ALLOW_HEADER_IDENTITY is off: a test push reaches real devices, so it needs a signed identity"},
				},
			},
		},
		"/api/v1/notifications": map[string]any{
			"get": map[string]any{
				"summary":     "List durable notification inbox items and unread badge count",
				"operationId": "listNotifications",
				"tags":        pushTags,
				"security":    apiSecurity,
				"parameters":  []map[string]any{oaQueryParam("unread_only", "Filter to unread items only (true|false)"), oaQueryParam("limit", "Maximum items to return (default 50)")},
				"responses":   map[string]any{"200": map[string]any{"description": "Durable notification inbox list", "content": oaJSONContent(oaEnvelope(oaRef("NotificationInboxList")))}},
			},
		},
		"/api/v1/notifications/read": map[string]any{
			"post": map[string]any{
				"summary":     "Mark specific notification IDs or all notifications as read",
				"operationId": "markNotificationsRead",
				"tags":        pushTags,
				"security":    apiSecurity,
				"requestBody": map[string]any{"required": true, "content": oaJSONContent(oaRef("MarkNotificationsReadRequest"))},
				"responses":   map[string]any{"200": map[string]any{"description": "Updated read count and remaining unread count"}, "400": map[string]any{"description": "Validation error"}},
			},
		},
		"/api/v1/notifications/stream": map[string]any{
			"get": map[string]any{
				"summary":     "Open a live Server-Sent Events (SSE) notification stream with Last-Event-ID replay",
				"operationId": "streamNotifications",
				"tags":        pushTags,
				"security":    apiSecurity,
				"parameters":  []map[string]any{oaHeaderParam("Last-Event-ID", "Resume missed notifications after this event ID")},
				"responses": map[string]any{
					"200": map[string]any{
						"description": "Server-Sent Events stream (connected, notification, inbox_read)",
						"content":     map[string]any{"text/event-stream": map[string]any{"schema": map[string]any{"type": "string"}}},
					},
				},
			},
		},
	}
}

func openAPIVerticalMutationPaths(apiSecurity []map[string][]string) map[string]any {
	return map[string]any{
		"/api/v1/orders/express":       oaPostMutation(apiSecurity, "Place an Abeta Fresh express order (compat route)", "placeExpressOrderCompat", "Abeta Fresh", "ExpressOrderRequest", false),
		"/api/v1/fresh/orders/express": oaPostMutation(apiSecurity, "Place an Abeta Fresh 8-minute express order", "placeFreshExpressOrder", "Abeta Fresh", "ExpressOrderRequest", false),
		"/api/v1/bites/orders":         oaPostMutation(apiSecurity, "Place an Abeta Bites food delivery order", "placeFoodOrder", "Abeta Bites", "ExpressOrderRequest", false),
		"/api/v1/pulse/bookings":       oaPostMutation(apiSecurity, "Book Abeta Pulse event or cinema tickets", "bookPulseTickets", "Abeta Pulse", "BookingRequest", true),
		"/api/v1/mart/orders":          oaPostMutation(apiSecurity, "Place an Abeta Mart marketplace order", "placeMartOrder", "Abeta Mart", "ExpressOrderRequest", false),
		"/api/v1/spark/swipe":          oaPostMutation(apiSecurity, "Record an Abeta Spark swipe decision", "recordSparkSwipe", "Abeta Spark", "SwipeRequest", true),
		"/api/v1/trade/rfq":            oaPostMutation(apiSecurity, "Submit an Abeta Trade B2B Request For Quotation", "submitTradeRFQ", "Abeta Trade", "RFQRequest", true),
		"/api/v1/pay/transfers":        oaPostMutation(apiSecurity, "Execute an Abeta Pay instant or scheduled P2P transfer", "executePayTransfer", "Abeta Pay", "TransferRequest", false),
		"/api/v1/pay/cards/controls":   oaPostMutation(apiSecurity, "Update Abeta Pay smart metal card security & spend limit controls", "updatePayCardControls", "Abeta Pay", "CardControlRequest", false),
	}
}
