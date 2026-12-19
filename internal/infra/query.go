package infra

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"time"

	"github.com/duckdb/duckdb-go/v2"
	"github.com/shopspring/decimal"

	"github.com/krisdiano/ymbi-go/internal/domain"
)

func cell(value any, kind string) *string {
	var text string
	switch v := value.(type) {
	case nil:
		return nil
	case duckdb.Decimal:
		text = decimal.NewFromBigInt(v.Value, -int32(v.Scale)).StringFixed(int32(v.Scale))
	case time.Time:
		switch kind {
		case "DATE":
			text = v.Format(time.DateOnly)
		case "TIME":
			text = v.Format("15:04:05.000000")
		default:
			text = v.Format("2006-01-02T15:04:05.000000")
		}
	case []byte:
		text = base64.StdEncoding.EncodeToString(v)
	case []any, map[string]any:
		b, _ := json.Marshal(v)
		text = string(b)
	default:
		text = fmt.Sprint(v)
	}
	return &text
}

func (s *Store) Query(ctx context.Context, q string, limit int) (domain.Result, error) {
	out := domain.Result{Rows: [][]*string{}}
	err := s.transaction(ctx, false, func(r *repo) error {
		// Conn.Prepare rejects multiple statements. PrepareContext executes their prefix.
		err := r.conn.Raw(func(raw any) error {
			stmt, err := raw.(*duckdb.Conn).Prepare(q)
			if err != nil {
				return err
			}
			defer stmt.Close()
			return nil
		})
		if err != nil {
			return err
		}
		rows, err := r.conn.QueryContext(ctx, q)
		if err != nil {
			return err
		}
		defer rows.Close()
		cols, err := rows.ColumnTypes()
		if err != nil {
			return err
		}
		for _, c := range cols {
			out.Columns = append(out.Columns, domain.Column{Name: c.Name(), Type: c.DatabaseTypeName()})
		}
		values := make([]any, len(cols))
		args := make([]any, len(cols))
		for i := range args {
			args[i] = &values[i]
		}
		for rows.Next() {
			if out.Count == limit {
				out.Truncated = true
				break
			}
			if err = rows.Scan(args...); err != nil {
				return err
			}
			row := make([]*string, len(cols))
			for i, v := range values {
				row[i] = cell(v, out.Columns[i].Type)
			}
			out.Rows = append(out.Rows, row)
			out.Count++
		}
		return rows.Err()
	})
	return out, err
}
