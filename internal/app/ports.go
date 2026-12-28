// Package app holds use cases. Ports (repository interfaces, TxManager, Clock) are
// declared here, on the consumer side; adapters implement them.
package app

import (
	"context"
	"time"

	"gearboxcrm/internal/domain"
)

// TxManager runs fn in one database transaction; repositories pick the tx from ctx.
type TxManager interface {
	Do(ctx context.Context, fn func(ctx context.Context) error) error
}

type Clock interface{ Now() time.Time }

type SystemClock struct{ Loc *time.Location }

func (c SystemClock) Now() time.Time { return time.Now().In(c.Loc) }

// Today is the current calendar date in the reports' timezone (as UTC midnight).
func Today(c Clock) time.Time {
	n := c.Now()
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
}

// Page is a 1-based page request.
type Page struct {
	Number int
	Size   int
}

const maxPage = 1_000_000 // keeps the offset within int32

func (p Page) Norm() Page {
	p.Number = min(max(p.Number, 1), maxPage)
	if p.Size < 1 || p.Size > 200 {
		p.Size = 25
	}
	return p
}

func (p Page) Offset() int { return (p.Number - 1) * p.Size }

// Paged is a page of results with the total count.
type Paged[T any] struct {
	Items []T
	Total int
	Page  Page
}

func (p Paged[T]) Pages() int {
	if p.Page.Size == 0 {
		return 1
	}
	return max(1, (p.Total+p.Page.Size-1)/p.Page.Size)
}

func (p Paged[T]) HasPrev() bool { return p.Page.Number > 1 }
func (p Paged[T]) HasNext() bool { return p.Page.Number < p.Pages() }

// ---- auth ----

type UserRepo interface {
	CreateUser(ctx context.Context, u domain.NewUser, hash string) (domain.User, error)
	UserByLogin(ctx context.Context, login string) (domain.User, string, error)
	UserByID(ctx context.Context, id int64) (domain.User, error)
	ListUsers(ctx context.Context) ([]domain.User, error)
	SetUserActive(ctx context.Context, id int64, active bool) error
	SetPassword(ctx context.Context, id int64, hash string) error
	PasswordHash(ctx context.Context, id int64) (string, error)
	SetLocale(ctx context.Context, id int64, locale string) error
}

type SessionRepo interface {
	CreateSession(ctx context.Context, s domain.Session, tokenHash []byte) (int64, error)
	SessionByToken(ctx context.Context, tokenHash []byte) (domain.Session, domain.User, error)
	TouchSession(ctx context.Context, id int64, lastSeen, expires time.Time) error
	DeleteSession(ctx context.Context, userID, id int64) error
	DeleteUserSessions(ctx context.Context, userID, exceptID int64) error
	ListSessions(ctx context.Context, userID int64, now time.Time) ([]domain.Session, error)
	DeleteExpiredSessions(ctx context.Context, now time.Time) (int64, error)
}

type PasswordHasher interface {
	Hash(pw string) (string, error)
	Verify(pw, hash string) (bool, error)
}

// ---- catalog (shared) ----

type CatalogRepo interface {
	ListManufacturers(ctx context.Context, q string) ([]domain.Manufacturer, error)
	CreateManufacturer(ctx context.Context, name string) (domain.Manufacturer, error)
	RenameManufacturer(ctx context.Context, id int64, name string) error
	DeleteManufacturer(ctx context.Context, id int64) error

	ListModels(ctx context.Context, q string, limit int) ([]domain.DeviceModel, error)
	ModelByID(ctx context.Context, id int64) (domain.DeviceModel, error)
	CreateModel(ctx context.Context, manufacturerID int64, name string) (domain.DeviceModel, error)
	UpdateModel(ctx context.Context, id, manufacturerID int64, name string) error
	DeleteModel(ctx context.Context, id int64) error

	ListCategories(ctx context.Context) ([]domain.PartCategory, error)
	SaveCategory(ctx context.Context, c domain.PartCategory) error

	ListParts(ctx context.Context, f PartFilter) ([]domain.Part, error)
	PartByID(ctx context.Context, id int64) (domain.Part, error)
	CreatePart(ctx context.Context, p domain.Part) (domain.Part, error)
	UpdatePart(ctx context.Context, p domain.Part) error
	// PartInUse: some master stocks, installed, sold or planned the part.
	PartInUse(ctx context.Context, id int64) (bool, error)
	DeletePart(ctx context.Context, id int64) error

	// merging duplicates
	ManufacturerByID(ctx context.Context, id int64) (domain.Manufacturer, error)
	LockManufacturers(ctx context.Context, ids ...int64) error
	LockModels(ctx context.Context, ids ...int64) error
	LockParts(ctx context.Context, ids ...int64) error
	ModelNamed(ctx context.Context, manufacturerID int64, name string) (domain.DeviceModel, error)
	PartNamed(ctx context.Context, manufacturerID int64, name string) (domain.Part, error)
	ModelsByManufacturer(ctx context.Context, manufacturerID int64) ([]domain.DeviceModel, error)
	PartsByManufacturer(ctx context.Context, manufacturerID int64) ([]domain.Part, error)
	MoveDevicesToModel(ctx context.Context, fromID, toID int64) error
	MovePartRefs(ctx context.Context, fromID, toID int64) error
}

type PartFilter struct {
	Q        string
	Kind     domain.PartKind
	Category string
	Limit    int
}

// ---- clients & devices ----

type ClientRepo interface {
	ListClients(ctx context.Context, s domain.Scope, q string, p Page) ([]ClientRow, int, error)
	ClientByID(ctx context.Context, s domain.Scope, id int64) (domain.Client, error)
	ClientByPhone(ctx context.Context, s domain.Scope, phone string) (domain.Client, error)
	CreateClient(ctx context.Context, s domain.Scope, c domain.Client) (domain.Client, error)
	UpdateClient(ctx context.Context, s domain.Scope, c domain.Client) error
	DeleteClient(ctx context.Context, s domain.Scope, id int64) error
}

// ClientRow is a client in a list with aggregates.
type ClientRow struct {
	domain.Client
	Devices   int
	Orders    int
	LastVisit *time.Time
}

type DeviceRepo interface {
	DevicesByClient(ctx context.Context, s domain.Scope, clientID int64) ([]domain.Device, error)
	DeviceByID(ctx context.Context, s domain.Scope, id int64) (domain.Device, error)
	CreateDevice(ctx context.Context, s domain.Scope, d domain.Device) (domain.Device, error)
	UpdateDevice(ctx context.Context, s domain.Scope, d domain.Device) error
	Visits(ctx context.Context, s domain.Scope, deviceID int64) ([]domain.Visit, error)
	Installations(ctx context.Context, s domain.Scope, deviceID int64) ([]domain.Installation, error)
	CreateInstallation(ctx context.Context, s domain.Scope, i domain.Installation, lineID *int64) (int64, error)
	DeleteInstallation(ctx context.Context, s domain.Scope, deviceID, id int64) error
}

// ---- inventory ----

type StockRepo interface {
	ListStock(ctx context.Context, s domain.Scope, f StockFilter) ([]domain.StockItem, error)
	StockItem(ctx context.Context, s domain.Scope, partID int64) (domain.StockItem, error)
	EnsureStockItem(ctx context.Context, s domain.Scope, partID int64) error
	UpdateStockItem(ctx context.Context, s domain.Scope, partID int64, salePrice domain.Money, minQty domain.Qty) error
	SetSalePrice(ctx context.Context, s domain.Scope, partID int64, price domain.Money) error
	Lots(ctx context.Context, s domain.Scope, partID int64, onlyLeft bool) ([]domain.Lot, error)
	// LockLots returns lots with stock in FIFO order, locked FOR UPDATE.
	LockLots(ctx context.Context, s domain.Scope, partID int64) ([]domain.Lot, error)
	CreateLot(ctx context.Context, s domain.Scope, r domain.Receipt) (int64, error)
	ChangeLotQty(ctx context.Context, s domain.Scope, lotID int64, delta domain.Qty) error
	AddMove(ctx context.Context, s domain.Scope, m domain.Move, orderItemID *int64) error
	Moves(ctx context.Context, s domain.Scope, partID int64, limit int) ([]domain.Move, error)
	// NetConsumed returns per-lot net quantities still consumed by an order item.
	NetConsumed(ctx context.Context, s domain.Scope, orderItemID int64) ([]domain.Allocation, error)
}

type StockFilter struct {
	Q              string
	Kind           domain.PartKind
	Category       string
	ManufacturerID int64
	BelowMin       bool
}

// ---- service templates ----

type TemplateRepo interface {
	ListTemplates(ctx context.Context, s domain.Scope, activeOnly bool) ([]domain.ServiceTemplate, error)
	TemplateByID(ctx context.Context, s domain.Scope, id int64) (domain.ServiceTemplate, error)
	SaveTemplate(ctx context.Context, s domain.Scope, t domain.ServiceTemplate) (int64, error)
}

// ---- orders ----

type OrderRepo interface {
	NextOrderSeq(ctx context.Context, s domain.Scope, year int) (int, error)
	CreateOrder(ctx context.Context, s domain.Scope, o domain.Order) (int64, error)
	OrderByID(ctx context.Context, s domain.Scope, id int64) (domain.Order, error)
	// LockOrder locks the order row FOR UPDATE until the end of the transaction.
	LockOrder(ctx context.Context, s domain.Scope, id int64) error
	ListOrders(ctx context.Context, s domain.Scope, f OrderFilter, p Page) ([]OrderRow, int, error)
	UpdateOrderInfo(ctx context.Context, s domain.Scope, o domain.Order) error
	SetOrderStatus(ctx context.Context, s domain.Scope, id int64, from, to domain.OrderStatus, issuedOn *time.Time) error

	AddLine(ctx context.Context, s domain.Scope, orderID int64, l domain.Line) (int64, error)
	UpdateLine(ctx context.Context, s domain.Scope, lineID int64, name string, qty domain.Qty, price domain.Money) error
	DeleteLine(ctx context.Context, s domain.Scope, lineID int64) error
	AddLineItem(ctx context.Context, s domain.Scope, lineID int64, it domain.LineItem) (int64, error)
	UpdateLineItem(ctx context.Context, s domain.Scope, itemID int64, qty domain.Qty, cost domain.Money) error
	DeleteLineItem(ctx context.Context, s domain.Scope, itemID int64) error
	SetReplaces(ctx context.Context, s domain.Scope, lineID int64, installationIDs []int64) error

	CloseInstallations(ctx context.Context, s domain.Scope, orderID int64, ids []int64, on time.Time) error
	ReopenInstallations(ctx context.Context, s domain.Scope, orderID int64) error
	// InstallationsReplaced: a component installed by the order is already removed, or
	// a line of another (not cancelled) order replaces it.
	InstallationsReplaced(ctx context.Context, s domain.Scope, orderID int64) (bool, error)
	DeleteOrderInstallations(ctx context.Context, s domain.Scope, orderID int64) error
	StatusLog(ctx context.Context, s domain.Scope, orderID int64) ([]StatusChange, error)
}

type OrderFilter struct {
	Q        string
	Statuses []domain.OrderStatus
	ClientID int64
	DeviceID int64
	From, To *time.Time
}

type OrderRow struct {
	ID          int64
	Number      string
	Status      domain.OrderStatus
	ReceivedOn  time.Time
	IssuedOn    *time.Time
	ClientID    int64
	ClientName  string
	DeviceID    int64
	DeviceTitle string
	Complaint   string
	SpeedBefore *domain.Speed
	SpeedAfter  *domain.Speed
	BBMassG     float64
	Shots       *int64 // reported at intake: shots since the previous visit
	Works       string // line names, comma-separated
	Totals      domain.Totals
}

type StatusChange struct {
	From *domain.OrderStatus
	To   domain.OrderStatus
	At   time.Time
}

// ---- analytics ----

type AnalyticsRepo interface {
	MonthlyFinance(ctx context.Context, s domain.Scope, from, to time.Time) ([]MonthFinance, error)
	MonthlyWriteOffs(ctx context.Context, s domain.Scope, tz string, from, to time.Time) (map[time.Time]domain.Money, error)
	PartConsumption(ctx context.Context, s domain.Scope, from, to time.Time) ([]PartUse, error)
	TopClients(ctx context.Context, s domain.Scope, from, to time.Time, limit int) ([]ClientStat, error)
	ClientFlow(ctx context.Context, s domain.Scope, from, to time.Time) ([]ClientFlowMonth, error)
	ModelStats(ctx context.Context, s domain.Scope, from, to time.Time) ([]ModelStat, error)
	AllInstallations(ctx context.Context, s domain.Scope) ([]InstallationFact, error)
	AllVisits(ctx context.Context, s domain.Scope) (map[int64][]domain.Visit, error)
	DailyConsumption(ctx context.Context, s domain.Scope, tz string) (map[int64][]domain.Consumption, error)
	ClientSummary(ctx context.Context, s domain.Scope, from, to time.Time) (ClientSummary, error)
	DeviceModels(ctx context.Context, s domain.Scope) (map[int64]int64, error)
}

// ClientSummary: clients with visits in a period.
type ClientSummary struct {
	Clients         int
	Visits          int
	AvgIntervalDays float64 // between visits, over clients with ≥2 visits
	AvgDevices      float64 // devices per visiting client
}

func (c ClientSummary) AvgVisits() float64 {
	if c.Clients == 0 {
		return 0
	}
	return float64(c.Visits) / float64(c.Clients)
}

type MonthFinance struct {
	Month     time.Time
	Orders    int
	Revenue   domain.Money
	Cost      domain.Money // cost of goods in issued orders
	WriteOffs domain.Money // stock adjustments (defects, shortages)
}

func (m MonthFinance) Expenses() domain.Money { return m.Cost + m.WriteOffs }
func (m MonthFinance) Profit() domain.Money   { return m.Revenue - m.Expenses() }

// MarginPct is profit / revenue in percent (0 when there is no revenue).
func (m MonthFinance) MarginPct() float64 {
	if m.Revenue == 0 {
		return 0
	}
	return float64(m.Profit()) * 100 / float64(m.Revenue)
}

func (m MonthFinance) AvgCheck() domain.Money {
	if m.Orders == 0 {
		return 0
	}
	return m.Revenue / domain.Money(m.Orders)
}

type PartUse struct {
	PartID       int64
	PartName     string
	Unit         domain.Unit
	Kind         domain.PartKind
	CategoryCode *string
	InServices   domain.Qty
	AsComponents domain.Qty
	Qty          domain.Qty
	Cost         domain.Money
}

type ClientStat struct {
	ClientID int64
	Name     string
	Team     string
	Visits   int
	Devices  int
	Totals   domain.Totals
}

type ClientFlowMonth struct {
	Month      time.Time
	Clients    int
	NewClients int
	Visits     int
}

func (c ClientFlowMonth) Returning() int { return c.Clients - c.NewClients }

type ModelStat struct {
	ModelID       int64
	Model         string
	Devices       int
	Repairs       int
	AvgShots      int64
	ShotReports   int
	Replacements  int
	TopCategories []CategoryCount
	AnnualShots   int64 // mean yearly shots of the model's devices (with ≥60 days of history)
	AnnualSamples int
}

type CategoryCount struct {
	Code  string
	Count int
}

type InstallationFact struct {
	ID          int64
	DeviceID    int64
	PartID      int64
	PartName    string
	Unit        domain.Unit
	Qty         domain.Qty
	InstalledOn time.Time
	RemovedOn   *time.Time
	ModelID     int64
	Model       string
}
