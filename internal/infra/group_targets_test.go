package infra

import (
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/krisdiano/ymbi-go/internal/domain"
	"github.com/krisdiano/ymbi-go/internal/module"
	"github.com/krisdiano/ymbi-go/internal/service"
)

func TestMonthlyTargetsWithoutGroupSnapshots(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dated.duckdb")
	raw, err := sqlx.Open("duckdb", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = raw.Exec(`CREATE TABLE product_groups(id VARCHAR PRIMARY KEY, name VARCHAR, members JSON, priority BIGINT);
    INSERT INTO product_groups VALUES ('a','新组名','[]',1),('b','其它组','[]',2);
    CREATE TABLE monthly_targets(biz_month_date DATE,channel_level2 VARCHAR, product_group_id VARCHAR,product_group_name VARCHAR,
        net_valid_quantity BIGINT,net_valid_amount DECIMAL(18,2),net_delivered_quantity BIGINT,net_delivered_amount DECIMAL(18,2),
        PRIMARY KEY(biz_month_date,channel_level2,product_group_id));
    INSERT INTO monthly_targets VALUES
        ('2026-12-01','门店','a','旧组名',10,1.23,8,1.00),
        ('2027-01-01','门店','a','旧组名',22,2.00,11,1.01),
        ('2027-01-01','线上','a','旧组名',33,3.00,22,2.00),
        ('2027-01-01','线上','b','其它组',44,4.00,33,3.00);
    CREATE TABLE monthly_target_catalogs(biz_month_date DATE PRIMARY KEY,catalog JSON NOT NULL);
    INSERT INTO monthly_target_catalogs VALUES ('2026-12-01','{}');`)
	if err != nil {
		t.Fatal(err)
	}
	if err = raw.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := Open(path, time.Minute, 100)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	check := func(query string, want int) {
		t.Helper()
		var got int
		if err := db.db.Get(&got, query); err != nil || got != want {
			t.Fatalf("%s: got %d, want %d, err %v", query, got, want, err)
		}
	}
	check(`SELECT count(*) FROM information_schema.columns WHERE table_name='monthly_target_catalogs'
        OR (table_name='monthly_targets' AND column_name='product_group_name')`, 0)
	check(`SELECT count(*) FROM monthly_targets WHERE biz_month_date='2026-12-01' AND net_valid_amount=1.23`, 1)
	check(`SELECT count(*) FROM monthly_targets WHERE biz_month_date='2027-01-01'`, 3)
	// Force the second delete to fail after the target rows have been removed.
	if _, err = db.db.Exec(`CREATE TABLE blocker(id VARCHAR REFERENCES product_groups(id)); INSERT INTO blocker VALUES ('a')`); err != nil {
		t.Fatal(err)
	}
	svc := service.Service{Store: db}
	if err = svc.DeleteGroup(t.Context(), "a", "新组名"); err == nil {
		t.Fatal("expected delete to fail")
	}
	check("SELECT count(*) FROM monthly_targets WHERE product_group_id='a'", 3)
	check("SELECT count(*) FROM product_groups WHERE id='a'", 1)
	if _, err = db.db.Exec("DROP TABLE blocker"); err != nil {
		t.Fatal(err)
	}
	if err = svc.DeleteGroup(t.Context(), "a", "新组名"); err != nil {
		t.Fatal(err)
	}
	check("SELECT count(*) FROM monthly_targets WHERE product_group_id='a'", 0)
	check("SELECT count(*) FROM product_groups WHERE id='a'", 0)
	check("SELECT count(*) FROM monthly_targets WHERE product_group_id='b' AND net_valid_quantity=44", 1)
	if _, err = db.db.Exec(`INSERT INTO monthly_targets VALUES
		('2027-01-01','线上','gone',1,0,0,0),
		('2026-12-01','线上','gone',2,0,0,0),
		('2026-12-01','门店','gone',3,0,0,0)`); err != nil {
		t.Fatal(err)
	}
	month := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	svc.Location = time.UTC
	settings, err := svc.Targets(t.Context(), month)
	if err != nil {
		t.Fatal(err)
	}
	preview, err := svc.Preview(t.Context(), month, module.PeriodOverrides{})
	if err != nil {
		t.Fatal(err)
	}
	for _, payload := range []map[string]any{settings, preview} {
		if !slices.Equal(payload["orphan_targets"].([]domain.OrphanMonth), []domain.OrphanMonth{{Month: "2027-01", Count: 1}, {Month: "2026-12", Count: 2}}) {
			t.Fatal(payload)
		}
	}
	check("SELECT count(*) FROM monthly_targets", 4)
	for _, want := range []int64{3, 0} {
		res, err := svc.CleanOrphanTargets(t.Context())
		if err != nil || res["deleted_rows"] != want {
			t.Fatal(res, err)
		}
	}
	check("SELECT count(*) FROM monthly_targets", 1)
	check("SELECT count(*) FROM monthly_targets WHERE product_group_id='b' AND net_valid_quantity=44", 1)
}
