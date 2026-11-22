//go:build explain

// EXPLAIN ANALYZE of the application's queries on a seeded volume (make db-explain):
// every sqlc query goes through explainDB, which prints its execution time and sequential
// scans. FULL=<QueryName> prints the whole plan of one query.
package pg_test

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"gearboxcrm/internal/adapters/pg/db"
)

// explainDB runs EXPLAIN ANALYZE before every sqlc query and prints the plan summary.
type explainDB struct {
	pool *pgxpool.Pool
	name string
	full bool
}

func (e *explainDB) explain(ctx context.Context, sql string, args ...any) {
	rows, err := e.pool.Query(ctx, "EXPLAIN (ANALYZE, BUFFERS) "+sql, args...)
	if err != nil {
		fmt.Printf("%-28s EXPLAIN error: %v\n", e.name, err)
		return
	}
	defer rows.Close()
	var lines []string
	for rows.Next() {
		var l string
		_ = rows.Scan(&l)
		lines = append(lines, l)
	}
	exec := ""
	var notes []string
	for _, l := range lines {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "Execution Time") {
			exec = strings.TrimPrefix(t, "Execution Time: ")
		}
		if strings.Contains(t, "Seq Scan") && !strings.Contains(t, "rows=0 ") {
			notes = append(notes, t)
		}
	}
	fmt.Printf("%-28s %12s\n", e.name, exec)
	for _, n := range notes {
		fmt.Printf("%-28s   · %s\n", "", n)
	}
	if e.full {
		fmt.Println(strings.Join(lines, "\n"))
	}
}

func (e *explainDB) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, nil // writes are not analysed
}
func (e *explainDB) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	e.explain(ctx, sql, args...)
	return e.pool.Query(ctx, sql, args...)
}
func (e *explainDB) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	e.explain(ctx, sql, args...)
	return e.pool.QueryRow(ctx, sql, args...)
}

func d(s string) time.Time { t, _ := time.Parse("2006-01-02", s); return t }

func TestExplain(t *testing.T) {
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, os.Getenv("GB_TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	full := os.Getenv("FULL")
	q := func(name string) *db.Queries { return db.New(&explainDB{pool: pool, name: name, full: full == name}) }
	m := int64(1)
	var deviceID, clientID, orderID, partID int64
	_ = pool.QueryRow(ctx, "SELECT id, client_id FROM devices WHERE master_id = 1 ORDER BY id LIMIT 1").Scan(&deviceID, &clientID)
	_ = pool.QueryRow(ctx, "SELECT max(id) FROM orders WHERE master_id = 1").Scan(&orderID)
	_ = pool.QueryRow(ctx, "SELECT part_id FROM order_line_items WHERE master_id = 1 GROUP BY part_id ORDER BY count(*) DESC LIMIT 1").Scan(&partID)
	from, to := d("2026-01-01"), d("2027-01-01")
	open := []string{"accepted", "in_progress", "waiting_parts", "ready"}

	_, _ = 	q("ListOrders(board)").ListOrders(ctx, db.ListOrdersParams{MasterID: m, Statuses: open, Lim: 500})
	_, _ = 	q("ListOrders(all, page 1)").ListOrders(ctx, db.ListOrdersParams{MasterID: m, Statuses: []string{}, Lim: 25})
	_, _ = 	q("ListOrders(search)").ListOrders(ctx, db.ListOrdersParams{MasterID: m, Statuses: []string{}, Q: "Фамилия12", Lim: 25})
	_, _ = 	q("ListOrders(client card)").ListOrders(ctx, db.ListOrdersParams{MasterID: m, Statuses: []string{}, ClientID: clientID, Lim: 200})
	_, _ = 	q("ListOrders(device card)").ListOrders(ctx, db.ListOrdersParams{MasterID: m, Statuses: []string{}, DeviceID: deviceID, Lim: 200})
	_, _ = 	q("OrderByID").OrderByID(ctx, db.OrderByIDParams{MasterID: m, ID: orderID})
	_, _ = 	q("OrderLines").OrderLines(ctx, db.OrderLinesParams{MasterID: m, OrderID: orderID})
	_, _ = 	q("OrderLineItems").OrderLineItems(ctx, db.OrderLineItemsParams{MasterID: m, OrderID: orderID})
	_, _ = 	q("ListClients(page 1)").ListClients(ctx, db.ListClientsParams{MasterID: m, Lim: 25})
	_, _ = 	q("ListClients(search)").ListClients(ctx, db.ListClientsParams{MasterID: m, Q: "Team 7", Lim: 25})
	_, _ = 	q("DeviceVisits").DeviceVisits(ctx, db.DeviceVisitsParams{MasterID: m, DeviceID: deviceID})
	_, _ = 	q("DeviceInstallations").DeviceInstallations(ctx, db.DeviceInstallationsParams{MasterID: m, DeviceID: deviceID})
	_, _ = 	q("ListStock").ListStock(ctx, db.ListStockParams{MasterID: m})
	_, _ = 	q("StockItem").StockItem(ctx, db.StockItemParams{MasterID: m, PartID: partID})
	_, _ = 	q("LockLots").LockLots(ctx, db.LockLotsParams{MasterID: m, PartID: partID})
	_, _ = 	q("Moves").Moves(ctx, db.MovesParams{MasterID: m, PartID: partID, Lim: 100})
	_, _ = 	q("MonthlyFinance").MonthlyFinance(ctx, db.MonthlyFinanceParams{MasterID: m, DateFrom: from, DateTo: to})
	_, _ = 	q("MonthlyWriteOffs").MonthlyWriteOffs(ctx, db.MonthlyWriteOffsParams{MasterID: m, Tz: "Europe/Moscow", DateFrom: from, DateTo: to})
	_, _ = 	q("PartConsumption").PartConsumption(ctx, db.PartConsumptionParams{MasterID: m, DateFrom: from, DateTo: to})
	_, _ = 	q("TopClients").TopClients(ctx, db.TopClientsParams{MasterID: m, DateFrom: from, DateTo: to, Lim: 50})
	_, _ = 	q("ClientFlow").ClientFlow(ctx, db.ClientFlowParams{MasterID: m, DateFrom: from, DateTo: to})
	_, _ = 	q("ClientSummary").ClientSummary(ctx, db.ClientSummaryParams{MasterID: m, DateFrom: from, DateTo: to})
	_, _ = 	q("ModelStats").ModelStats(ctx, db.ModelStatsParams{MasterID: m, DateFrom: from, DateTo: to})
	_, _ = 	q("ModelCategoryReplacements").ModelCategoryReplacements(ctx, db.ModelCategoryReplacementsParams{MasterID: m, DateFrom: from, DateTo: to})
	_, _ = 	q("AllInstallations").AllInstallations(ctx, m)
	_, _ = 	q("AllVisits").AllVisits(ctx, m)
	_, _ = 	q("DailyConsumption").DailyConsumption(ctx, db.DailyConsumptionParams{MasterID: m, Tz: "Europe/Moscow"})
}
