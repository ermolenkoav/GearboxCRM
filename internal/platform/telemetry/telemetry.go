// Package telemetry sends slog records to an OpenTelemetry collector (OTLP/HTTP) alongside the
// usual local output.
//
// Export is enabled by the standard OTEL_EXPORTER_OTLP_ENDPOINT (or
// OTEL_EXPORTER_OTLP_LOGS_ENDPOINT), e.g. http://127.0.0.1:4318 for the shared collector in
// ../DataBases. Without it only the local handler is used, so tests, CI and other environments
// behave as before. Other standard variables apply as usual: OTEL_RESOURCE_ATTRIBUTES,
// OTEL_SERVICE_NAME, OTEL_SDK_DISABLED, OTEL_EXPORTER_OTLP_HEADERS…
//
// Keep in sync with the copies in InterviewPulse and go.kb.assistant.
package telemetry

import (
	"context"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/contrib/bridges/otelslog"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploghttp"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	"go.opentelemetry.io/otel/sdk/resource"
)

// Options describe the service in exported records.
type Options struct {
	// Service is service.name; it must match the job_name the collector scrapes /metrics under,
	// so logs and metrics of one service join in ClickHouse.
	Service string
	Version string
	// Level is the minimum level exported (normally the same as the local handler's).
	Level slog.Leveler
}

// Enabled reports whether an OTLP logs endpoint is configured.
func Enabled() bool {
	if strings.EqualFold(os.Getenv("OTEL_SDK_DISABLED"), "true") {
		return false
	}
	return os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT") != "" || os.Getenv("OTEL_EXPORTER_OTLP_LOGS_ENDPOINT") != ""
}

// Logger returns a logger that writes to local and, when Enabled, to the collector, plus a
// function that flushes buffered records; call it before the process exits. Export problems
// never fail the caller: they are reported through local at most once a minute.
func Logger(ctx context.Context, local slog.Handler, o Options) (*slog.Logger, func(context.Context) error) {
	noop := func(context.Context) error { return nil }
	if !Enabled() {
		return slog.New(local), noop
	}
	otel.SetErrorHandler(&throttled{log: slog.New(local), every: time.Minute})

	exp, err := otlploghttp.New(ctx)
	if err != nil {
		slog.New(local).Warn("otlp log export disabled", "err", err)
		return slog.New(local), noop
	}
	// Defaults first: OTEL_RESOURCE_ATTRIBUTES / OTEL_SERVICE_NAME override them.
	res, err := resource.New(ctx,
		resource.WithAttributes(
			attribute.String("service.name", o.Service),
			attribute.String("service.version", o.Version),
		),
		resource.WithHost(),
		resource.WithProcessPID(),
		resource.WithTelemetrySDK(),
		resource.WithFromEnv(),
	)
	if err != nil { // partial resource is still usable
		slog.New(local).Warn("otlp resource", "err", err)
	}
	lp := sdklog.NewLoggerProvider(
		sdklog.WithResource(res),
		sdklog.WithProcessor(sdklog.NewBatchProcessor(exp)),
	)
	remote := otelslog.NewHandler(o.Service, otelslog.WithLoggerProvider(lp), otelslog.WithVersion(o.Version))
	level := o.Level
	if level == nil {
		level = slog.LevelInfo
	}
	return slog.New(slog.NewMultiHandler(local, minLevel{remote, level})), lp.Shutdown
}

// minLevel drops records below level: the otelslog handler itself accepts every level.
type minLevel struct {
	slog.Handler
	level slog.Leveler
}

func (h minLevel) Enabled(ctx context.Context, l slog.Level) bool {
	return l >= h.level.Level() && h.Handler.Enabled(ctx, l)
}

func (h minLevel) WithAttrs(attrs []slog.Attr) slog.Handler {
	return minLevel{h.Handler.WithAttrs(attrs), h.level}
}

func (h minLevel) WithGroup(name string) slog.Handler {
	return minLevel{h.Handler.WithGroup(name), h.level}
}

// throttled reports OpenTelemetry SDK errors (e.g. the collector is down) to the local handler
// only, so they neither flood the console nor loop back into the exporter.
type throttled struct {
	log   *slog.Logger
	every time.Duration

	mu         sync.Mutex
	last       time.Time
	suppressed int
}

func (t *throttled) Handle(err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.last.IsZero() && time.Since(t.last) < t.every {
		t.suppressed++
		return
	}
	t.log.Warn("otlp log export", "err", err, "suppressed", t.suppressed)
	t.last, t.suppressed = time.Now(), 0
}
