// Package testdb gives integration tests a migrated, empty PostgreSQL database.
package testdb

import (
	"context"
	"net/url"
	"os"
	"strings"
	"testing"

	"gearboxcrm/internal/adapters/pg"
)

// Open connects to GB_TEST_DATABASE_URL (skipping the test if unset), migrates and
// truncates all working data. The database name must end with "_test".
func Open(t *testing.T) *pg.DB {
	t.Helper()
	dsn := os.Getenv("GB_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("GB_TEST_DATABASE_URL not set (make test-integration)")
	}
	if u, err := url.Parse(dsn); err != nil || !strings.HasSuffix(u.Path, "_test") {
		t.Fatalf("refusing to run: database name in %q must end with _test", dsn)
	}
	ctx := context.Background()
	d, err := pg.Open(ctx, dsn, 10)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	if err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	// Seeded dictionaries (manufacturers, categories) stay; user-added catalog rows go.
	if _, err := d.Pool.Exec(ctx, `TRUNCATE users, device_models RESTART IDENTITY CASCADE;
		DELETE FROM parts; DELETE FROM manufacturers WHERE id > 23;`); err != nil {
		t.Fatal(err)
	}
	return d
}
