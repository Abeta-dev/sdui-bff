package handler

func openAPISchemas() map[string]any {
	return oaMergeMaps(
		openAPIDiscoverySchemas(),
		openAPIVerticalSchemas(),
		openAPIAnalyticsSchemas(),
		openAPIPushDeviceSchemas(),
		openAPIPushInboxSchemas(),
	)
}

func openAPIDiscoverySchemas() map[string]any {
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
	}
}

func openAPIVerticalSchemas() map[string]any {
	return map[string]any{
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
	}
}

func openAPIAnalyticsSchemas() map[string]any {
	return map[string]any{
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
				"events":      map[string]any{"type": "array", "items": oaRef("AnalyticsEvent")},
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
				"recent_events":   map[string]any{"type": "array", "items": oaRef("AnalyticsEvent")},
			},
			"required": []string{"total_events", "by_event_name", "by_category", "by_page_id", "by_component_id", "recent_events"},
		},
	}
}

func openAPIPushDeviceSchemas() map[string]any {
	return map[string]any{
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
	}
}

func openAPIPushInboxSchemas() map[string]any {
	return map[string]any{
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
				"items":        map[string]any{"type": "array", "items": oaRef("NotificationInboxItem")},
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
				"inbox_item":         oaRef("NotificationInboxItem"),
				"unread_count":       map[string]any{"type": "integer"},
				"stream_subscribers": map[string]any{"type": "integer"},
				"delivery":           map[string]any{"type": "object", "additionalProperties": true},
			},
		},
	}
}
