package infra_test

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/krisdiano/ymbi-go/internal/domain"
	"github.com/krisdiano/ymbi-go/internal/infra"
	"github.com/krisdiano/ymbi-go/internal/service"
)

func TestImportFlushOverwriteAndRollback(t *testing.T) {
	ctx := t.Context()
	db, err := infra.Open(filepath.Join(t.TempDir(), "test.duckdb"), 5*time.Minute, 1000)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	svc := service.Service{Store: db, Location: time.UTC}
	day := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	upload := func(mode string, n int, bad bool) error {
		_, err := svc.Import(ctx, mode, func(emit func(domain.Sale) error) error {
			for i := 0; i < n; i++ {
				var row domain.Sale
				row.Day = day
				row.ID = "01"
				row.Name = "Pro"
				row.Secondary = "米家"
				if bad && i == n-1 {
					row.Name = "pro"
				}
				row.Values[1] = decimal.New(123, -2)
				if err := emit(row); err != nil {
					return err
				}
			}
			return nil
		})
		return err
	}
	if err = upload("append", 3001, false); err != nil {
		t.Fatal(err)
	}
	if err = upload("overwrite", 2001, true); err == nil {
		t.Fatal("name conflict accepted")
	}
	check := func(n int64) {
		t.Helper()
		err := db.Read(ctx, func(r domain.Reader) error {
			rows, err := r.ByProduct(domain.Filter{Range: domain.Range{Start: day, End: day}})
			if err != nil {
				return err
			}
			if len(rows) != 1 || rows[0].Records != n || !rows[0].Values[1].Equal(decimal.New(123*n, -2)) {
				t.Fatalf("unexpected rows %+v", rows)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	check(3001)
	failure := errors.New("stop after delete")
	err = db.Write(ctx, func(w domain.Writer) error {
		if err := w.Stage(func(emit func(domain.Sale) error) error {
			var row domain.Sale
			row.Day = day
			row.ID = "01"
			row.Name = "Pro"
			return emit(row)
		}); err != nil {
			return err
		}
		if err := w.DeleteDays(); err != nil {
			return err
		}
		return failure
	})
	if !errors.Is(err, failure) {
		t.Fatal(err)
	}
	check(3001)
	if err = upload("overwrite", 2, false); err != nil {
		t.Fatal(err)
	}
	check(2)
}
