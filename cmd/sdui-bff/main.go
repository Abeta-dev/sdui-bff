// Command sdui-bff starts the Abeta Multi-Vertical SDUI Domain BFF HTTP server
// powering Abeta Fresh, Abeta Bites, Abeta Pulse, Abeta Mart, Abeta Spark, Abeta Trade, and Abeta Pay.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/abeta-dev/go-app-kit/notifications"
	outboxpgstore "github.com/abeta-dev/go-app-kit/outbox/pgstore"
	"github.com/abeta-dev/go-libs/env"
	"github.com/abeta-dev/go-libs/fieldcrypto"
	"github.com/abeta-dev/go-libs/ginmw"
	"github.com/abeta-dev/go-libs/logger"
	"github.com/abeta-dev/go-libs/shutdown"
	"github.com/abeta-dev/sdui-bff/internal/domain"
	"github.com/abeta-dev/sdui-bff/internal/handler"
	"github.com/abeta-dev/sdui-bff/internal/infra/analyticsstore"
	"github.com/abeta-dev/sdui-bff/internal/infra/layoutclient"
	"github.com/abeta-dev/sdui-bff/internal/infra/pushstore"
	"github.com/abeta-dev/sdui-bff/internal/usecase"
	"github.com/abeta-dev/sdui-bff/internal/verticals/bites"
	"github.com/abeta-dev/sdui-bff/internal/verticals/fresh"
	"github.com/abeta-dev/sdui-bff/internal/verticals/mart"
	"github.com/abeta-dev/sdui-bff/internal/verticals/pay"
	"github.com/abeta-dev/sdui-bff/internal/verticals/pulse"
	"github.com/abeta-dev/sdui-bff/internal/verticals/spark"
	"github.com/abeta-dev/sdui-bff/internal/verticals/trade"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Build metadata injected at compile time via -ldflags -X.
var (
	version   = "dev"
	commit    = "none"
	buildDate = "unknown"
)

type appConfig struct {
	Port              string
	Addr              string
	GinMode           string
	LogLevel          string
	LayoutEngineURL   string
	JWTSecret         string
	RateLimitRPS      float64
	AllowedOrigins    []string
	ReadTimeout       time.Duration
	WriteTimeout      time.Duration
	IdleTimeout       time.Duration
	ShutdownTimeout   time.Duration
	VAPIDSubject      string
	VAPIDPublicKey    string
	VAPIDPrivateKey   string
	FCMProjectID      string
	FCMClientEmail    string
	FCMPrivateKeyPEM  string
	APNSTeamID        string
	APNSKeyID         string
	APNSBundleID      string
	APNSPrivateKeyPEM string
	APNSSandbox       bool
	DatabaseURL       string
	PushEncryptionKey string
	PushAutoMigrate   bool
	// PushAllowMemoryFallback keeps serving with in-memory push storage when
	// DATABASE_URL is set but Postgres can't be used. Off by default, so a
	// broken database fails startup instead of silently losing data.
	PushAllowMemoryFallback bool
	// AllowHeaderIdentity lets unauthenticated push and inbox calls pick their
	// tenant and user with X-Tenant-ID / X-User-ID (local demos only).
	AllowHeaderIdentity bool
	JWTIssuer           string
	JWTAudience         string
}

func loadConfig() appConfig {
	port := strings.TrimSpace(env.String("PORT", "8085"))
	if port == "" {
		port = "8085"
	}
	addr := strings.TrimSpace(env.String("HTTP_ADDR", ":"+port))
	if addr == "" {
		addr = ":" + port
	}

	originsRaw := env.String("CORS_ALLOWED_ORIGINS", "*")
	parts := strings.Split(originsRaw, ",")
	origins := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			origins = append(origins, trimmed)
		}
	}
	if len(origins) == 0 {
		origins = []string{"*"}
	}

	var rateLimitRPS float64
	if rawRPS := strings.TrimSpace(os.Getenv("RATE_LIMIT_RPS")); rawRPS != "" {
		if parsed, err := strconv.ParseFloat(rawRPS, 64); err == nil && !math.IsNaN(parsed) && !math.IsInf(parsed, 0) && parsed > 0 {
			rateLimitRPS = parsed
		}
	}

	return appConfig{
		Port:                    port,
		Addr:                    addr,
		GinMode:                 env.String("GIN_MODE", gin.ReleaseMode),
		LogLevel:                strings.ToLower(strings.TrimSpace(env.String("LOG_LEVEL", "info"))),
		LayoutEngineURL:         strings.TrimSpace(env.String("LAYOUT_ENGINE_URL", "")),
		JWTSecret:               strings.TrimSpace(env.String("JWT_SECRET", "")),
		RateLimitRPS:            rateLimitRPS,
		AllowedOrigins:          origins,
		ReadTimeout:             env.Duration("HTTP_READ_TIMEOUT", 10*time.Second),
		WriteTimeout:            env.Duration("HTTP_WRITE_TIMEOUT", 15*time.Second),
		IdleTimeout:             env.Duration("HTTP_IDLE_TIMEOUT", 60*time.Second),
		ShutdownTimeout:         env.Duration("SHUTDOWN_TIMEOUT", 10*time.Second),
		VAPIDSubject:            strings.TrimSpace(env.String("PUSH_VAPID_SUBJECT", "")),
		VAPIDPublicKey:          strings.TrimSpace(env.String("PUSH_VAPID_PUBLIC_KEY", "")),
		VAPIDPrivateKey:         strings.TrimSpace(env.String("PUSH_VAPID_PRIVATE_KEY", "")),
		FCMProjectID:            strings.TrimSpace(env.String("FCM_PROJECT_ID", "")),
		FCMClientEmail:          strings.TrimSpace(env.String("FCM_CLIENT_EMAIL", "")),
		FCMPrivateKeyPEM:        strings.TrimSpace(env.String("FCM_PRIVATE_KEY_PEM", "")),
		APNSTeamID:              strings.TrimSpace(env.String("APNS_TEAM_ID", "")),
		APNSKeyID:               strings.TrimSpace(env.String("APNS_KEY_ID", "")),
		APNSBundleID:            strings.TrimSpace(env.String("APNS_BUNDLE_ID", "")),
		APNSPrivateKeyPEM:       strings.TrimSpace(env.String("APNS_PRIVATE_KEY_PEM", "")),
		APNSSandbox:             strings.EqualFold(strings.TrimSpace(env.String("APNS_SANDBOX", "false")), "true"),
		DatabaseURL:             strings.TrimSpace(env.String("DATABASE_URL", "")),
		PushEncryptionKey:       strings.TrimSpace(env.String("PUSH_ENCRYPTION_KEY", "")),
		PushAutoMigrate:         strings.EqualFold(strings.TrimSpace(env.String("PUSH_AUTO_MIGRATE", "false")), "true"),
		PushAllowMemoryFallback: strings.EqualFold(strings.TrimSpace(env.String("PUSH_ALLOW_MEMORY_FALLBACK", "false")), "true"),
		AllowHeaderIdentity:     strings.EqualFold(strings.TrimSpace(env.String("ALLOW_HEADER_IDENTITY", "false")), "true"),
		JWTIssuer:               strings.TrimSpace(env.String("JWT_ISSUER", "")),
		JWTAudience:             strings.TrimSpace(env.String("JWT_AUDIENCE", "")),
	}
}

func newLogger(level string) *slog.Logger {
	var slogLevel slog.Level
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "debug":
		slogLevel = slog.LevelDebug
	case "warn", "warning":
		slogLevel = slog.LevelWarn
	case "error":
		slogLevel = slog.LevelError
	default:
		slogLevel = slog.LevelInfo
	}
	return slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slogLevel})).
		With(
			slog.String("service", "abeta-sdui-bff"),
			slog.String("version", version),
		)
}

// initPGPushStore opens the Postgres push and inbox store. It returns nil
// stores and no error when DATABASE_URL is unset, and an error when DATABASE_URL
// is set but the store can't be used.
func initPGPushStore(cfg appConfig, log *slog.Logger) (domain.PushInboxStore, notifications.PushDeviceStore, *pgxpool.Pool, error) {
	if cfg.DatabaseURL == "" {
		return nil, nil, nil, nil
	}
	if len(cfg.PushEncryptionKey) < fieldcrypto.MinKeyLength {
		return nil, nil, nil, fmt.Errorf("DATABASE_URL is set but PUSH_ENCRYPTION_KEY is shorter than %d bytes", fieldcrypto.MinKeyLength)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	pool, poolErr := pgxpool.New(ctx, cfg.DatabaseURL)
	if poolErr != nil {
		return nil, nil, nil, fmt.Errorf("postgres pool init: %w", poolErr)
	}
	// pgxpool.New only parses the DSN; Ping opens a connection, so an
	// unreachable or misconfigured database fails startup here.
	if pingErr := pool.Ping(ctx); pingErr != nil {
		pool.Close()
		return nil, nil, nil, fmt.Errorf("postgres ping: %w", pingErr)
	}

	keyring, krErr := fieldcrypto.NewKeyring([]byte(cfg.PushEncryptionKey), fieldcrypto.WithInfo("sdui-bff:push"))
	if krErr != nil {
		pool.Close()
		return nil, nil, nil, fmt.Errorf("push fieldcrypto keyring init: %w", krErr)
	}

	pgOutbox, obErr := outboxpgstore.NewStore(pool)
	if obErr != nil {
		pool.Close()
		return nil, nil, nil, fmt.Errorf("postgres outbox store init: %w", obErr)
	}

	pgPushStore, pgErr := pushstore.NewPGStore(pool, keyring, pushstore.WithPGOutboxStore(pgOutbox))
	if pgErr != nil {
		pool.Close()
		return nil, nil, nil, fmt.Errorf("postgres push store init: %w", pgErr)
	}

	if cfg.PushAutoMigrate {
		migCtx, migCancel := context.WithTimeout(context.Background(), 15*time.Second)
		migErr := pgPushStore.ApplyMigrations(migCtx)
		migCancel()
		if migErr != nil {
			pool.Close()
			return nil, nil, nil, fmt.Errorf("postgres push auto-migration: %w", migErr)
		}
	}
	log.Info("push and inbox storage: postgres")
	return pgPushStore, pgPushStore.DeviceStore(), pool, nil
}

func initPushSubsystem(cfg appConfig, log *slog.Logger) (*usecase.PushService, *pushstore.SSEBroadcaster, *pgxpool.Pool, error) {
	pushInboxStore, pushDeviceStore, pgPool, pgErr := initPGPushStore(cfg, log)
	if pgErr != nil {
		if !cfg.PushAllowMemoryFallback {
			return nil, nil, nil, fmt.Errorf("%w (set PUSH_ALLOW_MEMORY_FALLBACK=true to run with in-memory push storage)", pgErr)
		}
		log.Warn("postgres push storage unavailable; using in-memory push storage (PUSH_ALLOW_MEMORY_FALLBACK)", slog.Any("error", pgErr))
	}
	if pushInboxStore == nil {
		memStore := pushstore.NewStore(0)
		pushInboxStore = memStore
		pushDeviceStore = memStore.DeviceStore()
	}

	sseBroadcaster := pushstore.NewSSEBroadcaster()
	deliveryEngine, err := pushstore.NewDeliveryEngine(pushDeviceStore, pushstore.EngineConfig{
		VAPIDSubject:      cfg.VAPIDSubject,
		VAPIDPublicKey:    cfg.VAPIDPublicKey,
		VAPIDPrivateKey:   cfg.VAPIDPrivateKey,
		FCMProjectID:      cfg.FCMProjectID,
		FCMClientEmail:    cfg.FCMClientEmail,
		FCMPrivateKeyPEM:  cfg.FCMPrivateKeyPEM,
		APNSTeamID:        cfg.APNSTeamID,
		APNSKeyID:         cfg.APNSKeyID,
		APNSBundleID:      cfg.APNSBundleID,
		APNSPrivateKeyPEM: cfg.APNSPrivateKeyPEM,
		APNSSandbox:       cfg.APNSSandbox,
	})
	// Assign through the interface only when the engine exists: a nil
	// *DeliveryEngine stored in the interface would be non-nil and panic.
	var delivery domain.PushDeliveryEngine
	if err != nil || deliveryEngine == nil {
		log.Warn("push delivery engine initialized in inbox-only mode", slog.Any("error", err))
	} else {
		delivery = deliveryEngine
	}
	return usecase.NewPushService(pushInboxStore, delivery, sseBroadcaster), sseBroadcaster, pgPool, nil
}

// validateAuthConfig fails fast on JWT settings that would otherwise boot a
// server that is either open (issuer or audience set without a secret) or
// rejects every authenticated request (a secret below the minimum length).
func validateAuthConfig(cfg appConfig) error {
	secret := strings.TrimSpace(cfg.JWTSecret)
	if secret == "" {
		if cfg.JWTIssuer != "" || cfg.JWTAudience != "" {
			return errors.New("JWT_ISSUER or JWT_AUDIENCE is set but JWT_SECRET is empty, so auth would be off; set JWT_SECRET or unset both")
		}
		return nil
	}
	if len(secret) < ginmw.MinJWTSecretBytes {
		return fmt.Errorf("JWT_SECRET is shorter than %d bytes", ginmw.MinJWTSecretBytes)
	}
	return nil
}

func buildServer(cfg appConfig, log *slog.Logger) (*http.Server, error) {
	if log == nil {
		log = logger.Default()
	}
	if err := validateAuthConfig(cfg); err != nil {
		return nil, err
	}
	gin.SetMode(cfg.GinMode)

	freshMod := fresh.New()
	bitesMod := bites.New()
	pulseMod := pulse.New()
	martMod := mart.New()
	sparkMod := spark.New()
	tradeMod := trade.New()
	payMod := pay.New()

	layoutClient := layoutclient.NewClient(cfg.LayoutEngineURL, nil)
	composer := usecase.NewScreenComposer(
		layoutClient, freshMod, bitesMod, pulseMod, martMod, sparkMod, tradeMod, payMod,
	)
	analyticsSvc := usecase.NewAnalyticsService(analyticsstore.NewInMemoryStore(0))
	pushSvc, sseBroadcaster, pgPool, err := initPushSubsystem(cfg, log)
	if err != nil {
		return nil, err
	}

	router := handler.NewRouter(handler.Dependencies{
		Composer:            composer,
		Actions:             usecase.NewActionExecutor(),
		Analytics:           analyticsSvc,
		Push:                pushSvc,
		NotificationHub:     sseBroadcaster.Hub(),
		LayoutClient:        layoutClient,
		Fresh:               freshMod,
		Bites:               bitesMod,
		Pulse:               pulseMod,
		Mart:                martMod,
		Spark:               sparkMod,
		Trade:               tradeMod,
		Pay:                 payMod,
		JWTSecret:           cfg.JWTSecret,
		RateLimitRPS:        cfg.RateLimitRPS,
		Logger:              log,
		AllowedOrigins:      cfg.AllowedOrigins,
		AllowHeaderIdentity: cfg.AllowHeaderIdentity,
		JWTIssuer:           cfg.JWTIssuer,
		JWTAudience:         cfg.JWTAudience,
		DBHealthCheck:       dbHealthCheck(pgPool),
	})

	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	protocols.SetUnencryptedHTTP2(true)
	protocols.SetHTTP2(true)

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           router,
		Protocols:         protocols,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       cfg.ReadTimeout,
		WriteTimeout:      cfg.WriteTimeout,
		IdleTimeout:       cfg.IdleTimeout,
	}
	srv.RegisterOnShutdown(func() {
		sseBroadcaster.Hub().CloseAll()
		if pgPool != nil {
			pgPool.Close()
		}
	})
	return srv, nil
}

// dbHealthCheck returns a /readyz check that pings pool, or nil when push
// storage runs in memory.
func dbHealthCheck(pool *pgxpool.Pool) func(context.Context) error {
	if pool == nil {
		return nil
	}
	return func(ctx context.Context) error {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		return pool.Ping(ctx)
	}
}

func run() error {
	cfg := loadConfig()
	log := newLogger(cfg.LogLevel)
	srv, err := buildServer(cfg, log)
	if err != nil {
		return err
	}

	mode := "standalone"
	if cfg.LayoutEngineURL != "" {
		mode = "layout-engine"
	}

	errCh := make(chan error, 1)
	go func() {
		log.Info("starting Abeta SDUI Domain BFF server",
			slog.String("addr", cfg.Addr),
			slog.String("mode", mode),
			slog.String("commit", commit),
			slog.String("build_date", buildDate),
			slog.Bool("auth_enabled", cfg.JWTSecret != ""),
			slog.Float64("rate_limit_rps", cfg.RateLimitRPS),
		)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- fmt.Errorf("listen and serve: %w", err)
		}
	}()

	mgr := shutdown.New(cfg.ShutdownTimeout)
	mgr.Register("http_server", func(ctx context.Context) error {
		log.Info("shutting down Abeta SDUI Domain BFF server")
		return srv.Shutdown(ctx)
	})

	waitCh := make(chan error, 1)
	go func() {
		waitCh <- mgr.Wait()
	}()

	select {
	case err := <-errCh:
		ctx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
		defer cancel()
		_ = mgr.Execute(ctx)
		return err
	case err := <-waitCh:
		if err != nil {
			return err
		}
	}

	log.Info("Abeta SDUI Domain BFF stopped cleanly")
	return nil
}

func main() {
	if err := run(); err != nil {
		logger.Default().Error("sdui-bff exited with error", slog.Any("error", err))
		os.Exit(1)
	}
}
