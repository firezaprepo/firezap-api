// Package config loads the server configuration from environment variables.
package config

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Config holds every setting the server needs. All values come from the environment
// (see .env.example), so the same binary runs anywhere without rebuilding.
type Config struct {
	AdminKey string
	// DataKey encrypts the secrets kept in the database (the Cloud API access token and app
	// secret). Empty keeps them unencrypted, as before 0.16. DataKeyOld is the previous key
	// during a key change: values under it are encrypted again with DataKey at start.
	DataKey     string
	DataKeyOld  string
	DatabaseURL string
	HTTPPort    int
	PublicURL   string
	// PanelURL is the address of the web dashboard. Requests to its host that open "/" are
	// sent to the dashboard; on any host it is also at /dashboard/.
	PanelURL        string
	WebhookTimeout  time.Duration
	DefaultLanguage string
	LogLevel        string
	// DeviceName is the name the phone shows under "Linked devices" for numbers linked from
	// now on. Numbers already linked keep the name they were linked with.
	DeviceName string
	// WebhookAllowPrivate lets webhooks reach loopback and private networks. Off by default:
	// with it on, whoever can set a webhook can make the server call into its own network.
	WebhookAllowPrivate bool
	// SendMinInterval is the minimum time between two messages sent by the same instance.
	// It keeps the sending pace close to normal human use, which protects the number.
	SendMinInterval time.Duration
	// SendMaxPerMinute and SendMaxPerHour cap the messages one instance sends in any 60-second
	// and 60-minute window (0 = no limit). SendQueueMax is how many send requests may wait
	// for their turn; more are refused with 429.
	SendMaxPerMinute int
	SendMaxPerHour   int
	SendQueueMax     int
	// MediaMaxBytes is the largest attachment the API sends or downloads. Files are held in
	// memory while sent, so this also bounds memory per request.
	MediaMaxBytes int64
	// MediaMemoryBytes is how much memory requests carrying files may hold at once
	// (MEDIA_MEMORY_MB): beyond it, large requests wait for each other.
	MediaMemoryBytes int64

	// SendDailySchedule is the most messages an instance sends per day, by how many days ago its
	// number was linked: the first value is day 0, the last one holds from then on. Empty = no
	// daily limit. A freshly linked number that sends like an old one is what WhatsApp's
	// anti-abuse looks for; growing the allowance day by day protects it.
	SendDailySchedule []int
	// SendNewChatSchedule is the same, counting only first messages to private chats this number
	// never talked to. Empty = no limit. Messaging strangers is the strongest spam signal.
	SendNewChatSchedule []int
	// SendBreakerThreshold failed sends in a row (WhatsApp refused, or the number is not on
	// WhatsApp) pause the instance's sending for SendBreakerCooldown. 0 = never pause.
	SendBreakerThreshold int
	SendBreakerCooldown  time.Duration

	// WebhookFailedRetention is how long events that could not be delivered are kept for a
	// retry from the dashboard or the API. 0 = drop them once the last attempt fails.
	WebhookFailedRetention time.Duration

	// DBConnectTimeout is how long the server keeps trying to reach the database when it
	// starts. After a reboot the database container may come up after the API; without the
	// wait the API would exit and depend on the restart policy to try again.
	DBConnectTimeout time.Duration
	// DBMaxConns caps the database connections the server keeps open (DB_MAX_CONNS). The
	// same number is kept idle: without that, every burst of requests opened and closed
	// connections, and each new one costs the database far more than the query itself.
	DBMaxConns int

	// CloudGraphVersion is the Graph API version used by instances in Cloud API mode that do not
	// set their own.
	CloudGraphVersion string

	// SendLogDays is how many days the send log is kept (0 turns it off).
	SendLogDays int
}

// maxScheduleDays bounds the schedules: a year of daily values is far more than anyone needs.
const maxScheduleDays = 366

// parseSchedule reads "20,40,80" into [20 40 80]. Empty means no limit. Values must be
// positive and never decrease: a number does not become less trusted as it gets older.
func parseSchedule(key, raw string) ([]int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "0" {
		return nil, nil
	}
	parts := strings.Split(raw, ",")
	if len(parts) > maxScheduleDays {
		return nil, fmt.Errorf("%s has more than %d values", key, maxScheduleDays)
	}
	out := make([]int, len(parts))
	for i, p := range parts {
		n, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil || n < 1 || n > 1000000 {
			return nil, fmt.Errorf("%s must be a comma-separated list of positive numbers (e.g. 20,40,80)", key)
		}
		if i > 0 && n < out[i-1] {
			return nil, fmt.Errorf("%s must not decrease from one day to the next", key)
		}
		out[i] = n
	}
	return out, nil
}

var graphVersionRe = regexp.MustCompile(`^v[0-9]{1,2}\.[0-9]$`)

// minAdminKeyLength guards against weak admin keys: the admin key controls every instance.
const minAdminKeyLength = 24

// minDataKeyLength is the shortest FZ_DATA_KEY accepted (kept in step with seal.MinKeyLength).
const minDataKeyLength = 32

// Load reads the configuration from the environment and validates it.
func Load() (Config, error) {
	return load(os.Getenv)
}

func load(getenv func(string) string) (Config, error) {
	get := func(key, def string) string {
		if v := strings.TrimSpace(getenv(key)); v != "" {
			return v
		}
		return def
	}

	cfg := Config{
		AdminKey:        get("FZ_ADMIN_KEY", ""),
		DataKey:         get("FZ_DATA_KEY", ""),
		DataKeyOld:      get("FZ_DATA_KEY_OLD", ""),
		DatabaseURL:     get("DATABASE_URL", ""),
		PublicURL:       strings.TrimRight(get("PUBLIC_URL", ""), "/"),
		PanelURL:        strings.TrimRight(get("PANEL_URL", ""), "/"),
		DefaultLanguage: get("DEFAULT_LANGUAGE", "en"),
		LogLevel:        strings.ToLower(get("LOG_LEVEL", "info")),
		DeviceName:      get("DEVICE_NAME", "FireZAP"),
		// Kept in step with cloud.DefaultVersion (config does not import the cloud package).
		CloudGraphVersion: get("CLOUD_GRAPH_VERSION", "v23.0"),
	}
	if r := []rune(cfg.DeviceName); len(r) > 50 {
		cfg.DeviceName = string(r[:50])
	}

	var errs []error
	if cfg.AdminKey == "" {
		errs = append(errs, errors.New("FZ_ADMIN_KEY is required"))
	} else if len(cfg.AdminKey) < minAdminKeyLength {
		errs = append(errs, fmt.Errorf("FZ_ADMIN_KEY must have at least %d characters", minAdminKeyLength))
	}
	if cfg.DataKey != "" && len(cfg.DataKey) < minDataKeyLength {
		errs = append(errs, fmt.Errorf("FZ_DATA_KEY must have at least %d characters", minDataKeyLength))
	}
	if cfg.DataKeyOld != "" && cfg.DataKey == "" {
		errs = append(errs, errors.New("FZ_DATA_KEY_OLD needs FZ_DATA_KEY: the old key only decrypts, the new one encrypts again"))
	} else if cfg.DataKeyOld != "" && len(cfg.DataKeyOld) < minDataKeyLength {
		errs = append(errs, fmt.Errorf("FZ_DATA_KEY_OLD must have at least %d characters", minDataKeyLength))
	}
	if cfg.DatabaseURL == "" {
		errs = append(errs, errors.New("DATABASE_URL is required"))
	}

	port, err := strconv.Atoi(get("HTTP_PORT", "8080"))
	if err != nil || port < 1 || port > 65535 {
		errs = append(errs, errors.New("HTTP_PORT must be a number between 1 and 65535"))
	}
	cfg.HTTPPort = port

	timeout, err := strconv.Atoi(get("WEBHOOK_TIMEOUT", "10"))
	if err != nil || timeout < 1 || timeout > 120 {
		errs = append(errs, errors.New("WEBHOOK_TIMEOUT must be between 1 and 120 seconds"))
	}
	cfg.WebhookTimeout = time.Duration(timeout) * time.Second

	interval, err := strconv.Atoi(get("SEND_MIN_INTERVAL_MS", "1000"))
	if err != nil || interval < 0 || interval > 60000 {
		errs = append(errs, errors.New("SEND_MIN_INTERVAL_MS must be between 0 and 60000"))
	}
	cfg.SendMinInterval = time.Duration(interval) * time.Millisecond

	intIn := func(key, def string, min, max int) int {
		n, err := strconv.Atoi(get(key, def))
		if err != nil || n < min || n > max {
			errs = append(errs, fmt.Errorf("%s must be between %d and %d", key, min, max))
		}
		return n
	}
	cfg.SendMaxPerMinute = intIn("SEND_MAX_PER_MINUTE", "30", 0, 1000)
	cfg.SendMaxPerHour = intIn("SEND_MAX_PER_HOUR", "600", 0, 100000)
	cfg.SendQueueMax = intIn("SEND_QUEUE_MAX", "50", 1, 10000)
	cfg.SendLogDays = intIn("SEND_LOG_DAYS", "30", 0, 365)

	mediaMB, err := strconv.Atoi(get("MEDIA_MAX_MB", "16"))
	if err != nil || mediaMB < 1 || mediaMB > 100 {
		errs = append(errs, errors.New("MEDIA_MAX_MB must be between 1 and 100"))
	}
	cfg.MediaMaxBytes = int64(mediaMB) << 20
	cfg.MediaMemoryBytes = int64(intIn("MEDIA_MEMORY_MB", "512", 64, 65536)) << 20

	if cfg.SendDailySchedule, err = parseSchedule("SEND_DAILY_SCHEDULE", getenv("SEND_DAILY_SCHEDULE")); err != nil {
		errs = append(errs, err)
	}
	if cfg.SendNewChatSchedule, err = parseSchedule("SEND_NEW_CHAT_SCHEDULE", getenv("SEND_NEW_CHAT_SCHEDULE")); err != nil {
		errs = append(errs, err)
	}
	cfg.SendBreakerThreshold = intIn("SEND_PAUSE_AFTER_FAILURES", "5", 0, 1000)
	cfg.SendBreakerCooldown = time.Duration(intIn("SEND_PAUSE_MINUTES", "15", 1, 1440)) * time.Minute
	cfg.WebhookFailedRetention = time.Duration(intIn("WEBHOOK_FAILED_RETENTION_HOURS", "72", 0, 720)) * time.Hour
	cfg.DBConnectTimeout = time.Duration(intIn("DB_CONNECT_TIMEOUT_SECONDS", "120", 1, 3600)) * time.Second
	cfg.DBMaxConns = intIn("DB_MAX_CONNS", "40", 4, 1000)

	switch strings.ToLower(get("WEBHOOK_ALLOW_PRIVATE", "false")) {
	case "true", "1", "yes":
		cfg.WebhookAllowPrivate = true
	case "false", "0", "no":
	default:
		errs = append(errs, errors.New("WEBHOOK_ALLOW_PRIVATE must be true or false"))
	}

	if !graphVersionRe.MatchString(cfg.CloudGraphVersion) {
		errs = append(errs, errors.New("CLOUD_GRAPH_VERSION must look like v23.0"))
	}

	switch cfg.DefaultLanguage {
	case "en", "pt-BR":
	default:
		errs = append(errs, errors.New("DEFAULT_LANGUAGE must be en or pt-BR"))
	}
	switch cfg.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		errs = append(errs, errors.New("LOG_LEVEL must be debug, info, warn or error"))
	}

	return cfg, errors.Join(errs...)
}
