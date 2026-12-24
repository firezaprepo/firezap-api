package config

import (
	"strings"
	"testing"
	"time"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoadDefaults(t *testing.T) {
	cfg, err := load(env(map[string]string{
		"FZ_ADMIN_KEY": strings.Repeat("k", 32),
		"DATABASE_URL": "postgres://u:p@localhost/db",
	}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.HTTPPort != 8080 || cfg.DefaultLanguage != "en" || cfg.LogLevel != "info" {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
	if cfg.WebhookTimeout != 10*time.Second || cfg.SendMinInterval != time.Second {
		t.Fatalf("unexpected durations: %+v", cfg)
	}
}

func TestLoadRequiresStrongAdminKeyAndDatabase(t *testing.T) {
	_, err := load(env(map[string]string{"FZ_ADMIN_KEY": "short"}))
	if err == nil {
		t.Fatal("expected an error")
	}
	for _, want := range []string{"FZ_ADMIN_KEY", "DATABASE_URL"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error should mention %s: %v", want, err)
		}
	}
}

func TestLoadRejectsInvalidValues(t *testing.T) {
	_, err := load(env(map[string]string{
		"FZ_ADMIN_KEY":     strings.Repeat("k", 32),
		"DATABASE_URL":     "postgres://x",
		"HTTP_PORT":        "99999",
		"DEFAULT_LANGUAGE": "es",
		"LOG_LEVEL":        "loud",
	}))
	if err == nil {
		t.Fatal("expected an error")
	}
	for _, want := range []string{"HTTP_PORT", "DEFAULT_LANGUAGE", "LOG_LEVEL"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error should mention %s: %v", want, err)
		}
	}
}

func TestWebhookAllowPrivate(t *testing.T) {
	base := map[string]string{"FZ_ADMIN_KEY": strings.Repeat("k", 32), "DATABASE_URL": "postgres://x"}
	cfg, err := load(env(base))
	if err != nil || cfg.WebhookAllowPrivate {
		t.Fatalf("must be off by default: %v %+v", err, cfg.WebhookAllowPrivate)
	}
	base["WEBHOOK_ALLOW_PRIVATE"] = "true"
	if cfg, err = load(env(base)); err != nil || !cfg.WebhookAllowPrivate {
		t.Fatalf("true: %v %v", err, cfg.WebhookAllowPrivate)
	}
	base["WEBHOOK_ALLOW_PRIVATE"] = "maybe"
	if _, err = load(env(base)); err == nil || !strings.Contains(err.Error(), "WEBHOOK_ALLOW_PRIVATE") {
		t.Fatalf("invalid value accepted: %v", err)
	}
}

func TestSendLimits(t *testing.T) {
	base := map[string]string{"FZ_ADMIN_KEY": strings.Repeat("k", 32), "DATABASE_URL": "postgres://x"}
	cfg, err := load(env(base))
	if err != nil || cfg.SendMaxPerMinute != 30 || cfg.SendMaxPerHour != 600 || cfg.SendQueueMax != 50 {
		t.Fatalf("defaults: %v %d/%d/%d", err, cfg.SendMaxPerMinute, cfg.SendMaxPerHour, cfg.SendQueueMax)
	}
	base["SEND_MAX_PER_MINUTE"], base["SEND_MAX_PER_HOUR"] = "0", "0" // 0 turns a limit off
	if cfg, err = load(env(base)); err != nil || cfg.SendMaxPerMinute != 0 || cfg.SendMaxPerHour != 0 {
		t.Fatalf("zero: %v %+v", err, cfg)
	}
	for key, bad := range map[string]string{"SEND_MAX_PER_MINUTE": "-1", "SEND_MAX_PER_HOUR": "many", "SEND_QUEUE_MAX": "0"} {
		b := map[string]string{"FZ_ADMIN_KEY": strings.Repeat("k", 32), "DATABASE_URL": "postgres://x", key: bad}
		if _, err = load(env(b)); err == nil || !strings.Contains(err.Error(), key) {
			t.Errorf("%s=%q accepted: %v", key, bad, err)
		}
	}
}

func TestMediaMaxMB(t *testing.T) {
	base := map[string]string{"FZ_ADMIN_KEY": strings.Repeat("k", 32), "DATABASE_URL": "postgres://x"}
	cfg, err := load(env(base))
	if err != nil || cfg.MediaMaxBytes != 16<<20 {
		t.Fatalf("default must be 16 MB: %v %d", err, cfg.MediaMaxBytes)
	}
	base["MEDIA_MAX_MB"] = "64"
	if cfg, err = load(env(base)); err != nil || cfg.MediaMaxBytes != 64<<20 {
		t.Fatalf("64: %v %d", err, cfg.MediaMaxBytes)
	}
	for _, v := range []string{"0", "101", "lots"} {
		base["MEDIA_MAX_MB"] = v
		if _, err = load(env(base)); err == nil || !strings.Contains(err.Error(), "MEDIA_MAX_MB") {
			t.Errorf("%q accepted: %v", v, err)
		}
	}
}

func TestDailySchedulesAndPause(t *testing.T) {
	base := map[string]string{"FZ_ADMIN_KEY": strings.Repeat("k", 32), "DATABASE_URL": "postgres://u:p@localhost/db"}
	cfg, err := load(env(base))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SendDailySchedule != nil || cfg.SendNewChatSchedule != nil {
		t.Fatalf("daily limits must be off by default: %+v", cfg)
	}
	if cfg.SendBreakerThreshold != 5 || cfg.SendBreakerCooldown != 15*time.Minute || cfg.WebhookFailedRetention != 72*time.Hour {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}

	with := func(k, v string) map[string]string {
		m := map[string]string{}
		for a, b := range base {
			m[a] = b
		}
		m[k] = v
		return m
	}
	cfg, err = load(env(with("SEND_DAILY_SCHEDULE", " 20, 40 ,80 ")))
	if err != nil || len(cfg.SendDailySchedule) != 3 || cfg.SendDailySchedule[2] != 80 {
		t.Fatalf("schedule not read: %v %v", cfg.SendDailySchedule, err)
	}
	for _, bad := range []string{"20,abc", "40,20", "0,10", "-5", strings.Repeat("1,", 400) + "1"} {
		if _, err := load(env(with("SEND_NEW_CHAT_SCHEDULE", bad))); err == nil {
			t.Errorf("SEND_NEW_CHAT_SCHEDULE=%q must be refused", bad)
		}
	}
	if cfg, err := load(env(with("SEND_PAUSE_AFTER_FAILURES", "0"))); err != nil || cfg.SendBreakerThreshold != 0 {
		t.Fatalf("0 must turn the pause off: %v", err)
	}
	if cfg, err := load(env(with("WEBHOOK_FAILED_RETENTION_HOURS", "0"))); err != nil || cfg.WebhookFailedRetention != 0 {
		t.Fatalf("0 must turn the retention off: %v", err)
	}
}

func TestDeviceName(t *testing.T) {
	base := map[string]string{"FZ_ADMIN_KEY": strings.Repeat("k", 32), "DATABASE_URL": "postgres://u:p@localhost/db"}
	cfg, err := load(env(base))
	if err != nil || cfg.DeviceName != "FireZAP" {
		t.Fatalf("default device name = %q, %v", cfg.DeviceName, err)
	}
	base["DEVICE_NAME"] = "  Loja Centro  "
	if cfg, _ = load(env(base)); cfg.DeviceName != "Loja Centro" {
		t.Fatalf("device name = %q", cfg.DeviceName)
	}
	base["DEVICE_NAME"] = strings.Repeat("é", 80)
	if cfg, _ = load(env(base)); len([]rune(cfg.DeviceName)) != 50 {
		t.Fatalf("long device name kept %d runes", len([]rune(cfg.DeviceName)))
	}
}

func TestDBConnectTimeout(t *testing.T) {
	base := map[string]string{"FZ_ADMIN_KEY": strings.Repeat("k", 32), "DATABASE_URL": "postgres://u:p@localhost/db"}
	cfg, err := load(env(base))
	if err != nil || cfg.DBConnectTimeout != 2*time.Minute {
		t.Fatalf("default = %v, %v", cfg.DBConnectTimeout, err)
	}
	base["DB_CONNECT_TIMEOUT_SECONDS"] = "30"
	if cfg, err = load(env(base)); err != nil || cfg.DBConnectTimeout != 30*time.Second {
		t.Fatalf("30 s = %v, %v", cfg.DBConnectTimeout, err)
	}
	base["DB_CONNECT_TIMEOUT_SECONDS"] = "0"
	if _, err = load(env(base)); err == nil || !strings.Contains(err.Error(), "DB_CONNECT_TIMEOUT_SECONDS") {
		t.Fatalf("0 must be refused: %v", err)
	}
}

func TestDataKey(t *testing.T) {
	base := func(extra map[string]string) map[string]string {
		m := map[string]string{"FZ_ADMIN_KEY": strings.Repeat("k", 32), "DATABASE_URL": "postgres://x"}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}
	cfg, err := load(env(base(nil)))
	if err != nil || cfg.DataKey != "" {
		t.Fatalf("without a data key: %q %v", cfg.DataKey, err)
	}
	cfg, err = load(env(base(map[string]string{"FZ_DATA_KEY": strings.Repeat("d", 32), "FZ_DATA_KEY_OLD": strings.Repeat("o", 40)})))
	if err != nil || cfg.DataKey != strings.Repeat("d", 32) || cfg.DataKeyOld != strings.Repeat("o", 40) {
		t.Fatalf("keys: %+v %v", cfg, err)
	}
	for _, bad := range []map[string]string{
		{"FZ_DATA_KEY": "short"},
		{"FZ_DATA_KEY": strings.Repeat("d", 32), "FZ_DATA_KEY_OLD": "short"},
		{"FZ_DATA_KEY_OLD": strings.Repeat("o", 40)},
	} {
		if _, err := load(env(base(bad))); err == nil || !strings.Contains(err.Error(), "FZ_DATA_KEY") {
			t.Errorf("%v: %v", bad, err)
		}
	}
}
