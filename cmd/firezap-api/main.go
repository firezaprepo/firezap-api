// Command firezap-api runs the FireZAP API server.
package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib" // registers the "pgx" database/sql driver
	// Time zones inside the binary: the daily limits restart at midnight in TZ, and the image
	// has no zoneinfo of its own.
	"go.mau.fi/whatsmeow/proto/waCompanionReg"
	wastore "go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/store/sqlstore"
	waLog "go.mau.fi/whatsmeow/util/log"
	_ "time/tzdata"

	"github.com/firezaprepo/firezap-api/internal/cloud"
	"github.com/firezaprepo/firezap-api/internal/config"
	"github.com/firezaprepo/firezap-api/internal/dashboard"
	"github.com/firezaprepo/firezap-api/internal/httpapi"
	"github.com/firezaprepo/firezap-api/internal/instance"
	"github.com/firezaprepo/firezap-api/internal/seal"
	"github.com/firezaprepo/firezap-api/internal/store"
	"github.com/firezaprepo/firezap-api/internal/webhook"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "fatal:", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("invalid configuration:\n%w", err)
	}

	level := map[string]slog.Level{"debug": slog.LevelDebug, "info": slog.LevelInfo, "warn": slog.LevelWarn, "error": slog.LevelError}[cfg.LogLevel]
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: level}))
	wlog := waLog.Stdout("whatsmeow", strings.ToUpper(cfg.LogLevel), false)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	db, err := sql.Open("pgx", cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer db.Close()
	// Keep the connections open between requests: Go's default keeps only 2 idle, so under
	// load almost every request opened a new connection to PostgreSQL.
	db.SetMaxOpenConns(cfg.DBMaxConns)
	db.SetMaxIdleConns(cfg.DBMaxConns)
	db.SetConnMaxIdleTime(5 * time.Minute)
	db.SetConnMaxLifetime(time.Hour)
	if err := waitForDatabase(ctx, db, cfg.DBConnectTimeout, log); err != nil {
		return fmt.Errorf("connect to database: %w", err)
	}

	st := store.New(db)
	if err := st.Migrate(ctx); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	if cfg.DataKey != "" {
		box, err := seal.New(cfg.DataKey, cfg.DataKeyOld)
		if err != nil {
			return fmt.Errorf("FZ_DATA_KEY: %w", err)
		}
		st.WithBox(box)
	}
	report, err := st.SealCloudSecrets(ctx)
	if err != nil {
		return fmt.Errorf("encrypt the Cloud API secrets: %w", err)
	}
	if report.Sealed > 0 {
		log.Info("Cloud API secrets encrypted with FZ_DATA_KEY", "configurations", report.Sealed)
	}
	if report.Plain > 0 {
		log.Warn("Cloud API secrets are stored unencrypted: set FZ_DATA_KEY (32 characters or more) to encrypt them",
			"configurations", report.Plain)
	}
	if len(report.Unreadable) > 0 {
		log.Error("Cloud API secrets that FZ_DATA_KEY (and FZ_DATA_KEY_OLD) cannot decrypt: those instances stay offline until their access token and app secret are set again",
			"instances", report.Unreadable)
	}

	// The name shown on the phone under "Linked devices". With the platform left as unknown
	// the phone ignores the name and shows "Other device"; as a desktop it shows the name.
	// It is sent when a number is linked, so numbers already linked keep their old name.
	wastore.SetOSInfo(cfg.DeviceName, [3]uint32{0, 6, 0})
	wastore.DeviceProps.PlatformType = waCompanionReg.DeviceProps_DESKTOP.Enum()
	container := sqlstore.NewWithDB(db, "postgres", wlog.Sub("store"))
	if err := container.Upgrade(ctx); err != nil {
		return fmt.Errorf("prepare session store: %w", err)
	}

	hooks := webhook.NewDispatcher(cfg.WebhookTimeout, log, webhook.AddressPolicy{AllowPrivate: cfg.WebhookAllowPrivate}).
		WithQueue(st.Outbox(), cfg.WebhookFailedRetention)
	global, err := st.GlobalWebhook(ctx)
	if err != nil {
		return fmt.Errorf("read the global webhook: %w", err)
	}
	hooks.SetGlobal(global)
	go hooks.Run(ctx)
	if cfg.WebhookAllowPrivate {
		log.Warn("WEBHOOK_ALLOW_PRIVATE is on: webhooks may reach loopback and private networks")
	}
	manager := instance.NewManager(st, container, hooks, log, wlog, instance.SendLimits{
		MinInterval: cfg.SendMinInterval,
		PerMinute:   cfg.SendMaxPerMinute,
		PerHour:     cfg.SendMaxPerHour,
		QueueMax:    cfg.SendQueueMax,
	}, instance.DailyLimits{
		Schedule:        cfg.SendDailySchedule,
		NewChatSchedule: cfg.SendNewChatSchedule,
		PauseAfter:      cfg.SendBreakerThreshold,
		PauseFor:        cfg.SendBreakerCooldown,
	})
	// Graph API calls go to Meta only, under the same address checks as webhooks.
	manager.WithCloud(&cloud.Client{HTTP: webhook.SafeClient(time.Minute, webhook.AddressPolicy{}), Version: cfg.CloudGraphVersion})
	manager.WithSendLog(cfg.SendLogDays)
	if err := manager.Restore(ctx); err != nil {
		return fmt.Errorf("restore instances: %w", err)
	}
	defer manager.Shutdown()

	api := httpapi.New(cfg.AdminKey, manager, st, hooks.Policy(), cfg.MediaMaxBytes, log).
		WithDashboard(dashboard.Handler(cfg.DefaultLanguage, httpapi.Version, cfg.PublicURL), panelHost(cfg.PanelURL)).
		WithEvents(hooks).
		WithPublicURL(cfg.PublicURL).
		WithMediaMemory(cfg.MediaMemoryBytes)
	srv := &http.Server{
		Addr:              fmt.Sprintf(":%d", cfg.HTTPPort),
		Handler:           api.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		// Media uploads and downloads move up to MEDIA_MAX_MB, so the body timeouts are longer
		// than a JSON API would need.
		ReadTimeout:  2 * time.Minute,
		WriteTimeout: 3 * time.Minute,
		IdleTimeout:  120 * time.Second,
	}

	srv.RegisterOnShutdown(api.StopStreams)

	errCh := make(chan error, 1)
	go func() {
		log.Info("FireZAP API listening", "port", cfg.HTTPPort, "version", httpapi.Version)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}
	log.Info("shutting down")
	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancelShutdown()
	return srv.Shutdown(shutdownCtx)
}

// waitForDatabase pings the database until it answers or timeout passes. After a reboot the
// database may still be starting when the API starts; exiting at once would leave the numbers
// offline until the container restart policy runs the API again.
func waitForDatabase(ctx context.Context, db *sql.DB, timeout time.Duration, log *slog.Logger) error {
	deadline := time.Now().Add(timeout)
	wait := time.Second
	for attempt := 1; ; attempt++ {
		pingCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		err := db.PingContext(pingCtx)
		cancel()
		if err == nil {
			if attempt > 1 {
				log.Info("database is up", "attempts", attempt)
			}
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if time.Now().Add(wait).After(deadline) {
			return err
		}
		log.Warn("database not ready, trying again", "attempt", attempt, "in", wait.String(), "error", err)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
		if wait < 10*time.Second {
			wait *= 2
		}
	}
}

// panelHost returns the host of PANEL_URL ("" when unset or invalid).
func panelHost(panelURL string) string {
	u, err := url.Parse(panelURL)
	if err != nil {
		return ""
	}
	return u.Hostname()
}
