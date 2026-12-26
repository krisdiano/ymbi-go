package infra

import "github.com/jmoiron/sqlx"

// DuckDB needs a table rebuild to change the primary key. Keep the old
// records and the new constraint in the same transaction.
func initializeSchema(db *sqlx.DB) error {
	tx, err := db.Beginx()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var legacy bool
	err = tx.Get(&legacy, `SELECT count(*) > 0 AND count(*) FILTER (WHERE column_name='biz_month_date') = 0
        FROM information_schema.columns WHERE table_catalog=current_database()
        AND table_schema=current_schema() AND table_name='monthly_targets'`)
	if err != nil {
		return err
	}
	if legacy {
		if _, err = tx.Exec("ALTER TABLE monthly_targets RENAME TO monthly_targets_legacy"); err != nil {
			return err
		}
	}
	var legacyGroups bool
	err = tx.Get(&legacyGroups, `SELECT count(*) > 0 AND count(*) FILTER (WHERE column_name='priority') = 0
  FROM information_schema.columns WHERE table_catalog=current_database()
  AND table_schema=current_schema() AND table_name='product_groups'`)
	if err != nil {
		return err
	}
	if legacyGroups {
		if _, err = tx.Exec("ALTER TABLE product_groups RENAME TO product_groups_legacy"); err != nil {
			return err
		}
	}
	if _, err = tx.Exec(schema); err != nil {
		return err
	}
	if legacyGroups {
		if _, err = tx.Exec(`INSERT INTO product_groups(id,name,members,priority)
 SELECT id,name,members,row_number() OVER (ORDER BY name,id) FROM product_groups_legacy`); err != nil {
			return err
		}
		if _, err = tx.Exec("DROP TABLE product_groups_legacy"); err != nil {
			return err
		}
	}
	if legacy {
		if _, err = tx.Exec(`INSERT INTO monthly_targets
            SELECT DATE '2026-12-01', channel_level2, product_group_id, product_group_name,
                   net_valid_quantity, net_valid_amount, net_delivered_quantity, net_delivered_amount
            FROM monthly_targets_legacy`); err != nil {
			return err
		}
		if _, err = tx.Exec("DROP TABLE monthly_targets_legacy"); err != nil {
			return err
		}
	}
	return tx.Commit()
}
