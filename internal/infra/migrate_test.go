package infra_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/krisdiano/ymbi-go/internal/infra"
	"github.com/krisdiano/ymbi-go/internal/module"
	"github.com/krisdiano/ymbi-go/internal/service"
)

func TestDecemberTargetMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.duckdb")
	raw, err := sqlx.Open("duckdb", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = raw.Exec(`CREATE TABLE monthly_targets (
        channel_level2 VARCHAR, product_group_id VARCHAR, product_group_name VARCHAR,
        net_valid_quantity BIGINT, net_valid_amount DECIMAL(18,2),
        net_delivered_quantity BIGINT, net_delivered_amount DECIMAL(18,2),
        PRIMARY KEY(channel_level2,product_group_id));
        INSERT INTO monthly_targets VALUES ('店','a','组',8,1.25,6,0.01);
        CREATE TABLE product_groups(id VARCHAR PRIMARY KEY,name VARCHAR,members JSON);
        INSERT INTO product_groups VALUES ('a','组','[]');`)
	if err != nil {
		t.Fatal(err)
	}
	if err = raw.Close(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		db, err := infra.Open(path, time.Minute, 100)
		if err != nil {
			t.Fatal(err)
		}
		svc := service.Service{Store: db, Location: time.UTC}
		if err = svc.InitializeTargetCatalogs(t.Context()); err != nil {
			t.Fatal(err)
		}
		preview, err := svc.Preview(t.Context(), time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), module.PeriodOverrides{})
		if err != nil || preview["status"] != "ready" {
			t.Fatal(preview, err)
		}
		if err = db.Close(); err != nil {
			t.Fatal(err)
		}
	}
	raw, err = sqlx.Open("duckdb", path)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	var count int
	err = raw.Get(&count, `SELECT count(*) FROM monthly_targets WHERE biz_month_date=DATE '2026-12-01'
        AND channel_level2='店' AND product_group_id='a' AND product_group_name='组'
        AND net_valid_quantity=8 AND net_valid_amount=1.25 AND net_delivered_quantity=6 AND net_delivered_amount=0.01`)
	if err != nil || count != 1 {
		t.Fatal(count, err)
	}
	if _, err = raw.Exec("UPDATE monthly_targets SET biz_month_date=DATE '2026-12-02'"); err == nil {
		t.Fatal("non-first day accepted")
	}
}
