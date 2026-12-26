package domain

import (
	"context"
	"fmt"
	"time"

	"github.com/shopspring/decimal"
)

type Error struct {
	Code    string   `json:"code"`
	Message string   `json:"message"`
	Dates   []string `json:"conflict_dates,omitempty"`
}

func (e *Error) Error() string     { return e.Message }
func Fail(code, msg string) *Error { return &Error{Code: code, Message: msg} }
func Invalid(msg string, args ...any) *Error {
	return Fail("VALIDATION_ERROR", fmt.Sprintf(msg, args...))
}

type Range struct{ Start, End time.Time }
type Product struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type Group struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Members []Product `json:"members"`
}

type Channel struct{ Primary, Secondary string }
type Dimension struct {
	Channel
	Product
	Store, Category1, Category2, Category3 string
}

type Sale struct {
	Dimension
	Day    time.Time
	Values Metrics
}

type Metric int

const (
	ValidQuantity Metric = iota
	ValidAmount
	DeliveredQuantity
	DeliveredAmount
)

type Metrics [4]decimal.Decimal
type Filter struct {
	Range
	IDs     []string
	Exclude string
}

type Summary struct {
	Channel
	Product
	Bucket  string
	Records int64
	Values  Metrics
}

type TargetKey struct{ Channel, ID string }
type Target struct {
	TargetKey
	Values Metrics
}

type Session struct {
	Username  string `json:"username"`
	Expires   int64  `json:"expires_at"`
	Role      string `json:"role"`
	CanRead   bool   `json:"can_read"`
	CanWrite  bool   `json:"can_write"`
	CanExport bool   `json:"can_export"`
}

type Column struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

type Result struct {
	Columns   []Column    `json:"columns"`
	Rows      [][]*string `json:"rows"`
	Count     int         `json:"row_count"`
	Truncated bool        `json:"truncated"`
}

type SalesReader interface {
	Dates() ([]string, int64, error)
	Coverage(Filter) (int64, error)
	ByProduct(Filter) ([]Summary, error)
	ByMonthChannel(Filter) ([]Summary, error)
	ByDayChannel(Filter) ([]Summary, error)
	ByChannel(Filter) ([]Summary, error)
}

type OrphanMonth struct {
	Month string `db:"month" json:"month"`
	Count int64  `db:"rows" json:"rows"`
}

type Catalog interface {
	OrphanMonths() ([]OrphanMonth, error)
	Groups() ([]Group, error)
	Targets(time.Time) ([]Target, error)
	TargetMonths() ([]string, error)
}

type Reader interface {
	SalesReader
	Catalog
}

type Stream func(func(Sale) error) error
type Writer interface {
	Reader
	Stage(Stream) error
	NameConflict() (string, error)
	ExistingDays() ([]string, int64, error)
	DeleteDays() error
	Append() error
	SaveGroup(Group) error
	ReorderGroups([]string) error
	DeleteGroup(string) error
	SaveTarget(time.Time, Target) error
	DeleteGroupTargets(string) error
	DeleteOrphanTargets() (int64, error)
}

type Store interface {
	Read(context.Context, func(Reader) error) error
	Write(context.Context, func(Writer) error) error
	Dimensions(context.Context) ([]Dimension, error)
}

type Account struct {
	Username string `json:"username"`
	Role     string `json:"role"`
}

type Credential struct {
	Account
	Digest string `json:"-"`
}

type Accounts interface {
	List(context.Context) ([]Account, error)
	Lookup(context.Context, string) (Credential, error)
	Create(context.Context, Credential) error
	Reset(context.Context, string, string) error
	Delete(context.Context, string) error
	Find(context.Context, string, int64) (Session, error)
	Replace(context.Context, string, string, Session, int64) error
	Logout(context.Context, string) error
}

type Querier interface {
	Query(context.Context, string, int) (Result, error)
}
