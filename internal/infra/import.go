package infra

import (
	"database/sql/driver"

	"github.com/duckdb/duckdb-go/v2"
	"github.com/shopspring/decimal"

	"github.com/krisdiano/ymbi-go/internal/domain"
)

func optional(s string) driver.Value {
	if s == "" {
		return nil
	}
	return s
}

func amount(v decimal.Decimal) duckdb.Decimal {
	return duckdb.Decimal{Width: 18, Scale: 2, Value: v.Shift(2).BigInt()}
}

func (r *repo) Stage(stream domain.Stream) error {
	if err := r.exec(`CREATE TEMP TABLE incoming AS SELECT biz_date,channel_level1,channel_level2,channel_level3,
 category_level1,category_level2,category_level3,product_id,product_name,
 net_valid_quantity,net_valid_amount,net_delivered_quantity,net_delivered_amount FROM daily_sales LIMIT 0`); err != nil {
		return err
	}
	return r.conn.Raw(func(raw any) (err error) {
		a, err := duckdb.NewAppender(raw.(driver.Conn), "temp", "main", "incoming")
		if err != nil {
			return err
		}
		defer func() {
			if closeErr := a.Close(); err == nil {
				err = closeErr
			}
		}()
		count := 0
		return stream(func(v domain.Sale) error {
			if err := r.ctx.Err(); err != nil {
				return err
			}
			err := a.AppendRow(v.Day, optional(v.Primary), optional(v.Secondary), optional(v.Store), optional(v.Category1), optional(v.Category2), optional(v.Category3), v.ID, optional(v.Name),
				v.Values[0].IntPart(), amount(v.Values[1]), v.Values[2].IntPart(), amount(v.Values[3]))
			if err != nil {
				return err
			}
			count++
			if count%r.batch == 0 {
				return a.Flush()
			}
			return nil
		})
	})
}

func (r *repo) NameConflict() (string, error) {
	var id string
	err := r.conn.GetContext(r.ctx, &id, `SELECT coalesce(min(s.product_id),'') FROM daily_sales s
 JOIN (SELECT DISTINCT product_id,product_name FROM incoming) i USING(product_id)
 WHERE s.product_name IS DISTINCT FROM i.product_name`)
	return id, err
}

const matchingDays = " WHERE biz_date IN (SELECT biz_date FROM incoming)"

func (r *repo) ExistingDays() ([]string, int64, error) { return r.dayCounts(matchingDays) }
func (r *repo) DeleteDays() error                      { return r.exec("DELETE FROM daily_sales" + matchingDays) }
func (r *repo) Append() error {
	if err := r.exec("INSERT INTO daily_sales BY NAME SELECT * FROM incoming"); err != nil {
		return err
	}
	return r.exec("DROP TABLE incoming")
}
