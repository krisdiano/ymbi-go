package infra

import (
	"errors"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/krisdiano/ymbi-go/internal/domain"
	"github.com/krisdiano/ymbi-go/internal/service"
)

func TestGroupOrder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "groups.duckdb")
	legacy, err := sqlx.Open("duckdb", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = legacy.Exec(`CREATE TABLE product_groups(id VARCHAR PRIMARY KEY, name VARCHAR NOT NULL, members JSON NOT NULL);
 INSERT INTO product_groups VALUES ('a','Z','[]'),('b','B','[]'),('c','A','[]')`)
	if err != nil {
		t.Fatal(err)
	}
	if err = legacy.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := Open(path, time.Minute, 100)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := t.Context()
	svc := service.Service{Store: db}
	check := func(want ...string) {
		t.Helper()
		var got []string
		if err := db.db.Select(&got, "SELECT id FROM product_groups ORDER BY priority"); err != nil || !slices.Equal(got, want) {
			t.Fatal(err, got, want)
		}
		var ranks []int
		if err := db.db.Select(&ranks, "SELECT priority FROM product_groups ORDER BY priority"); err != nil {
			t.Fatal(err)
		}
		for i, p := range ranks {
			if p != i+1 {
				t.Fatal(ranks)
			}
		}
	}
	check("c", "b", "a")
	for _, bad := range []any{1, nil, 0, -1} {
		if _, err = db.db.Exec("INSERT INTO product_groups VALUES ('x','x','[]',?)", bad); err == nil {
			t.Fatalf("invalid priority %v accepted", bad)
		}
	}
	if err = svc.ReorderGroups(ctx, []string{"a", "c", "b"}); err != nil {
		t.Fatal(err)
	}
	check("a", "c", "b")
	rollback := errors.New("rollback")
	err = db.Write(ctx, func(w domain.Writer) error {
		if err := w.ReorderGroups([]string{"b", "c", "a"}); err != nil {
			return err
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
	check("a", "c", "b")
	// A concurrent append either follows a completed reorder or makes it stale.
	var wg sync.WaitGroup
	var appended, sorted error
	wg.Go(func() {
		appended = db.Write(ctx, func(w domain.Writer) error { return w.SaveGroup(domain.Group{ID: "d", Name: "D"}) })
	})
	wg.Go(func() { sorted = svc.ReorderGroups(ctx, []string{"b", "a", "c"}) })
	wg.Wait()
	if appended != nil {
		t.Fatal(appended)
	}
	var conflict *domain.Error
	if sorted == nil {
		check("b", "a", "c", "d")
	} else if errors.As(sorted, &conflict) && conflict.Code == "GROUP_LIST_CHANGED" {
		check("a", "c", "b", "d")
	} else {
		t.Fatal(sorted)
	}
}
