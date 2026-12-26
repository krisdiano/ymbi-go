package infra

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/krisdiano/ymbi-go/internal/domain"
)

// V2 stores PascalCase members inside the JSON column.
type member struct{ ProductId, ProductName string }

func (r *repo) Groups() ([]domain.Group, error) {
	groups := []domain.Group{}
	rows, err := r.conn.QueryContext(r.ctx, "SELECT id,name,members::VARCHAR FROM product_groups ORDER BY priority")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var g domain.Group
		var raw string
		var members []member
		if err = rows.Scan(&g.ID, &g.Name, &raw); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(raw), &members); err != nil {
			return nil, err
		}
		for _, m := range members {
			g.Members = append(g.Members, domain.Product{ID: m.ProductId, Name: m.ProductName})
		}
		groups = append(groups, g)
	}
	return groups, rows.Err()
}

func (r *repo) SaveGroup(g domain.Group) error {
	members := make([]member, len(g.Members))
	for i, m := range g.Members {
		members[i] = member{m.ID, m.Name}
	}
	data, err := json.Marshal(members)
	if err != nil {
		return err
	}
	return r.exec(`INSERT INTO product_groups(id,name,members,priority)
 VALUES (?,?,?, (SELECT coalesce(max(priority),0)+1 FROM product_groups))
 ON CONFLICT (id) DO UPDATE SET name=excluded.name,members=excluded.members`, g.ID, g.Name, string(data))
}

// Move the old ranks above the new range first. Direct swaps can violate
// DuckDB's immediate unique constraint even if the final order is valid.
func (r *repo) ReorderGroups(ids []string) error {
	data, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	if err = r.exec("UPDATE product_groups SET priority=priority+(SELECT max(priority) FROM product_groups)"); err != nil {
		return err
	}
	res, err := r.conn.ExecContext(r.ctx, `UPDATE product_groups AS g SET priority=CAST(p.key AS BIGINT)+1
  FROM json_each(?) AS p WHERE g.id=json_extract_string(p.value,'$')`, string(data))
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != int64(len(ids)) {
		return errors.New("incomplete product group reorder")
	}
	return nil
}

func (r *repo) DeleteGroup(id string) error {
	return r.exec("DELETE FROM product_groups WHERE id=?", id)
}

func (r *repo) Targets(month time.Time) ([]domain.Target, error) {
	rows, err := r.conn.QueryContext(r.ctx, `SELECT channel_level2,product_group_id,product_group_name,
 net_valid_quantity::VARCHAR,net_valid_amount::VARCHAR,net_delivered_quantity::VARCHAR,net_delivered_amount::VARCHAR FROM monthly_targets WHERE biz_month_date=?`, month.Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []domain.Target
	for rows.Next() {
		var t domain.Target
		if err = rows.Scan(&t.Channel, &t.ID, &t.Name, &t.Values[0], &t.Values[1], &t.Values[2], &t.Values[3]); err != nil {
			return nil, err
		}
		result = append(result, t)
	}
	return result, rows.Err()
}

func (r *repo) SaveTarget(month time.Time, t domain.Target) error {
	return r.exec(`INSERT OR REPLACE INTO monthly_targets(biz_month_date,channel_level2,product_group_id,product_group_name,
 net_valid_quantity,net_valid_amount,net_delivered_quantity,net_delivered_amount) VALUES(?,?,?,?,?,?,?,?)`, month.Format(time.DateOnly),
		t.Channel, t.ID, t.Name, t.Values[0].IntPart(), t.Values[1].String(), t.Values[2].IntPart(), t.Values[3].String())
}

func (r *repo) TargetMonths() ([]string, error) {
	months := []string{}
	err := r.conn.SelectContext(r.ctx, &months, `SELECT DISTINCT strftime(biz_month_date,'%Y-%m') AS target_month FROM monthly_targets ORDER BY target_month DESC`)
	return months, err
}

func (r *repo) MonthsWithoutCatalog() ([]time.Time, error) {
	var months []time.Time
	err := r.conn.SelectContext(r.ctx, &months, `SELECT biz_month_date FROM monthly_targets
        EXCEPT SELECT biz_month_date FROM monthly_target_catalogs`)
	return months, err
}

func (r *repo) TargetCatalog(month time.Time) (*domain.TargetCatalog, error) {
	var raw string
	err := r.conn.GetContext(r.ctx, &raw, "SELECT catalog::VARCHAR FROM monthly_target_catalogs WHERE biz_month_date=?", month.Format(time.DateOnly))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var snapshot domain.TargetCatalog
	if err = json.Unmarshal([]byte(raw), &snapshot); err != nil {
		return nil, err
	}
	return &snapshot, nil
}

func (r *repo) SaveTargetCatalog(month time.Time, v domain.TargetCatalog) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return r.exec("INSERT INTO monthly_target_catalogs(biz_month_date,catalog) VALUES (?,?)", month.Format(time.DateOnly), string(raw))
}
