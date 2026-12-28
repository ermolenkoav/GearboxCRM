// Package bootstrap wires adapters into use cases (composition root shared by the
// server, the CLI and integration tests).
package bootstrap

import (
	"time"

	"gearboxcrm/internal/adapters/pg"
	"gearboxcrm/internal/app"
	"gearboxcrm/internal/platform/password"
)

type Services struct {
	Auth      *app.AuthService
	Catalog   *app.CatalogService
	Clients   *app.ClientService
	Inventory *app.InventoryService
	Templates *app.TemplateService
	Orders    *app.OrderService
	Analytics *app.AnalyticsService
	Sessions  pg.Users
}

type Options struct {
	Clock    app.Clock
	Timezone string
	Auth     app.AuthConfig
	Hasher   app.PasswordHasher
}

func New(d *pg.DB, o Options) *Services {
	if o.Hasher == nil {
		o.Hasher = password.Default()
	}
	if o.Auth.IdleTTL == 0 {
		o.Auth = app.AuthConfig{IdleTTL: 7 * 24 * time.Hour, AbsoluteTTL: 30 * 24 * time.Hour}
	}
	users := pg.Users{DB: d}
	catalog := pg.Catalog{DB: d}
	clients := pg.Clients{DB: d}
	stock := pg.Stock{DB: d}
	orders := pg.Orders{DB: d}

	clientSvc := app.NewClientService(clients, clients, orders, d, o.Clock)
	inv := app.NewInventoryService(stock, catalog, d, o.Clock)
	return &Services{
		Auth:      app.NewAuthService(users, users, o.Hasher, d, o.Clock, o.Auth),
		Catalog:   app.NewCatalogService(catalog, d),
		Clients:   clientSvc,
		Inventory: inv,
		Templates: app.NewTemplateService(stock, stock),
		Orders:    app.NewOrderService(orders, clientSvc, clients, inv, stock, stock, catalog, d, o.Clock),
		Analytics: app.NewAnalyticsService(pg.Analytics{DB: d}, stock, o.Clock, o.Timezone),
		Sessions:  users,
	}
}
