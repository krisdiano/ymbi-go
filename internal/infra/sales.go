package infra

import (
	"context"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"

	"github.com/krisdiano/ymbi-go/internal/domain"
)

func (s *Store) Dimensions(ctx context.Context) ([]domain.Dimension, error) {
	s.cacheMu.Lock()
	defer s.cacheMu.Unlock()
	if time.Since(s.loaded) < s.ttl {
		return s.snapshot, nil
	}
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT coalesce(channel_level1,''),coalesce(channel_level2,''),coalesce(channel_level3,''),
 coalesce(category_level1,''),coalesce(category_level2,''),coalesce(category_level3,''),product_id,coalesce(product_name,'') FROM daily_sales`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []domain.Dimension
	for rows.Next() {
		var d domain.Dimension
		if err = rows.Scan(&d.Primary, &d.Secondary, &d.Store, &d.Category1, &d.Category2, &d.Category3, &d.ID, &d.Name); err != nil {
			return nil, err
		}
		result = append(result, d)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	s.snapshot = result
	s.loaded = time.Now()
	return result, nil
}

func (r *repo) dayCounts(where string) ([]string, int64, error) {
	var counts []struct {
		Day string
		N   int64
	}
	err := r.conn.SelectContext(r.ctx, &counts, "SELECT CAST(biz_date AS VARCHAR) AS day, count(*) AS n FROM daily_sales "+where+" GROUP BY biz_date ORDER BY biz_date")
	days := make([]string, 0, len(counts))
	var total int64
	for _, c := range counts {
		days = append(days, c.Day)
		total += c.N
	}
	return days, total, err
}

func (r *repo) Dates() ([]string, int64, error) { return r.dayCounts("") }
func condition(f domain.Filter) (string, []any, error) {
	q := " FROM daily_sales WHERE biz_date BETWEEN CAST(? AS DATE) AND CAST(? AS DATE)"
	args := []any{f.Start.Format(time.DateOnly), f.End.Format(time.DateOnly)}
	if f.Exclude != "" {
		q += " AND channel_level2 IS DISTINCT FROM ?"
		args = append(args, f.Exclude)
	}
	if len(f.IDs) > 0 {
		q += " AND product_id IN (?)"
		args = append(args, f.IDs)
	}
	return sqlx.In(q, args...)
}

func (r *repo) Coverage(f domain.Filter) (int64, error) {
	where, args, err := condition(f)
	if err != nil {
		return 0, err
	}
	var days int64
	err = r.conn.GetContext(r.ctx, &days, "SELECT count(DISTINCT biz_date)"+where, args...)
	return days, err
}

func (r *repo) ByProduct(f domain.Filter) ([]domain.Summary, error) {
	return r.aggregate(f, "coalesce(channel_level1,''),coalesce(channel_level2,''),product_id,coalesce(product_name,'')",
		func(v *domain.Summary) []any { return []any{&v.Primary, &v.Secondary, &v.ID, &v.Name} })
}

func (r *repo) ByMonthChannel(f domain.Filter) ([]domain.Summary, error) {
	return r.aggregate(f, "strftime(biz_date,'%Y-%m'),coalesce(channel_level2,'')",
		func(v *domain.Summary) []any { return []any{&v.Bucket, &v.Secondary} })
}

func (r *repo) ByDayChannel(f domain.Filter) ([]domain.Summary, error) {
	return r.aggregate(f, "biz_date::VARCHAR,coalesce(channel_level2,'')",
		func(v *domain.Summary) []any { return []any{&v.Bucket, &v.Secondary} })
}

func (r *repo) ByChannel(f domain.Filter) ([]domain.Summary, error) {
	return r.aggregate(f, "coalesce(channel_level2,'')",
		func(v *domain.Summary) []any { return []any{&v.Secondary} })
}

func (r *repo) aggregate(f domain.Filter, keys string, destinations func(*domain.Summary) []any) ([]domain.Summary, error) {
	where, args, err := condition(f)
	if err != nil {
		return nil, err
	}
	q := `SELECT ` + keys + `, count(*),
 sum(net_valid_quantity)::VARCHAR,sum(net_valid_amount)::VARCHAR,
 sum(net_delivered_quantity)::VARCHAR,sum(net_delivered_amount)::VARCHAR` + where + " GROUP BY ALL"
	rows, err := r.conn.QueryContext(r.ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []domain.Summary
	for rows.Next() {
		var v domain.Summary
		var values [4]string
		dest := append(destinations(&v), &v.Records, &values[0], &values[1], &values[2], &values[3])
		if err = rows.Scan(dest...); err != nil {
			return nil, err
		}
		for i, s := range values {
			v.Values[i], err = decimal.NewFromString(s)
			if err != nil {
				return nil, err
			}
		}
		result = append(result, v)
	}
	return result, rows.Err()
}
