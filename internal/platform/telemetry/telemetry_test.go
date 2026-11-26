package telemetry

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDisabledWithoutEndpoint(t *testing.T) {
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "")
	t.Setenv("OTEL_EXPORTER_OTLP_LOGS_ENDPOINT", "")
	var buf bytes.Buffer
	log, flush := Logger(context.Background(), slog.NewTextHandler(&buf, nil), Options{Service: "svc"})
	log.Info("hello")
	if err := flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "msg=hello") {
		t.Fatalf("local output missing: %q", buf.String())
	}
}

func TestSDKDisabled(t *testing.T) {
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "http://127.0.0.1:1")
	t.Setenv("OTEL_SDK_DISABLED", "true")
	if Enabled() {
		t.Fatal("OTEL_SDK_DISABLED=true must disable export")
	}
}

func TestExportsToCollector(t *testing.T) {
	bodies := make(chan []byte, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/logs" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		b, _ := io.ReadAll(r.Body)
		bodies <- b
		w.Header().Set("Content-Type", "application/x-protobuf")
	}))
	defer srv.Close()
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", srv.URL)
	t.Setenv("OTEL_EXPORTER_OTLP_COMPRESSION", "none") // readable protobuf in the assertion

	var buf bytes.Buffer
	log, flush := Logger(context.Background(), slog.NewTextHandler(&buf, nil),
		Options{Service: "svc-under-test", Version: "1.2.3", Level: slog.LevelInfo})
	log.Debug("dropped-below-level")
	log.With("route", "GET /x").Warn("exported-record", "code", 500)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := flush(ctx); err != nil {
		t.Fatal(err)
	}
	var got []byte
	for len(bodies) > 0 {
		got = append(got, <-bodies...)
	}
	for _, want := range []string{"exported-record", "svc-under-test", "1.2.3", "route", "GET /x"} {
		if !bytes.Contains(got, []byte(want)) {
			t.Errorf("export payload lacks %q", want)
		}
	}
	if bytes.Contains(got, []byte("dropped-below-level")) {
		t.Error("record below Level was exported")
	}
	if !strings.Contains(buf.String(), "exported-record") {
		t.Error("local output missing")
	}
}

func TestThrottled(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	th := &throttled{log: slog.New(slog.NewTextHandler(&buf, nil)), every: time.Hour}
	for range 5 {
		th.Handle(io.ErrUnexpectedEOF)
	}
	if n := strings.Count(buf.String(), "otlp log export"); n != 1 {
		t.Fatalf("want 1 report, got %d: %s", n, buf.String())
	}
	if th.suppressed != 4 {
		t.Fatalf("suppressed = %d, want 4", th.suppressed)
	}
}
