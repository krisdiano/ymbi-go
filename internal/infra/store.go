package infra

import (
	"context"
	_ "embed"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/krisdiano/ymbi-go/internal/domain"
)

//go:embed schema.sql
var schema string

type Store struct {
	db        *sqlx.DB
	writeGate chan struct{}
	cacheMu   sync.Mutex
	loaded    time.Time
	ttl       time.Duration
	snapshot  []domain.Dimension
	batch     int
}

type repo struct {
	ctx   context.Context
	conn  *sqlx.Conn
	batch int
}

func Open(path string, ttl time.Duration, batch int) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	db, err := sqlx.Open("duckdb", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(8)
	if err = initializeSchema(db); err != nil {
		db.Close()
		return nil, err
	}
	_, err = db.Exec(`
 SET autoinstall_known_extensions=false;
 SET autoload_known_extensions=false;
 SET enable_external_access=false;
 SET lock_configuration=true;`)
	if err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db, ttl: ttl, batch: batch, writeGate: make(chan struct{}, 1)}, nil
}

func (s *Store) Close() error { return s.db.Close() }

// Pin the connection so the native Appender and SQL share a transaction.
// The Go driver does not implement sql.TxOptions.ReadOnly.
func (s *Store) transaction(ctx context.Context, write bool, fn func(*repo) error) error {
	begin := "BEGIN TRANSACTION READ ONLY"
	if write {
		select {
		case s.writeGate <- struct{}{}:
			defer func() { <-s.writeGate }()
		case <-ctx.Done():
			return ctx.Err()
		}
		begin = "BEGIN TRANSACTION"
	}
	c, err := s.db.Connx(ctx)
	if err != nil {
		return err
	}
	defer c.Close()
	if _, err = c.ExecContext(ctx, begin); err != nil {
		return err
	}
	committed := false
	defer func() {
		if !committed {
			_, _ = c.ExecContext(context.Background(), "ROLLBACK")
		}
	}()
	if err = fn(&repo{ctx, c, s.batch}); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	_, err = c.ExecContext(ctx, "COMMIT")
	committed = err == nil
	return err
}

func (s *Store) Read(ctx context.Context, fn func(domain.Reader) error) error {
	return s.transaction(ctx, false, func(r *repo) error { return fn(r) })
}

func (s *Store) Write(ctx context.Context, fn func(domain.Writer) error) error {
	return s.transaction(ctx, true, func(r *repo) error { return fn(r) })
}

func (r *repo) exec(q string, args ...any) error {
	_, err := r.conn.ExecContext(r.ctx, q, args...)
	return err
}
