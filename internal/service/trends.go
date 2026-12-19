package service

import (
	"context"
	"time"

	"github.com/krisdiano/ymbi-go/internal/domain"
	"github.com/krisdiano/ymbi-go/internal/module"
)

type monthPoint struct {
	Month   string `json:"month"`
	Records int64  `json:"records"`
	Status  string `json:"status"`
	Metrics object `json:"metrics"`
}

func (s *Service) Trends(ctx context.Context, f domain.Filter) (object, error) {
	var rows []domain.Summary
	err := s.Store.Read(ctx, func(r domain.Reader) error {
		var err error
		rows, err = r.ByMonth(f)
		return err
	})
	if err != nil {
		return nil, err
	}
	index := make(map[string]domain.Summary, len(rows))
	for _, row := range rows {
		index[row.Month] = row
	}
	current := time.Now().In(s.Location).Format(module.Month)
	items := make([]monthPoint, 0, module.Months(f.Range))
	for t := f.Start; !t.After(f.End); t = t.AddDate(0, 1, 0) {
		month := t.Format(module.Month)
		status := "completed"
		switch {
		case month == current:
			status = "current"
		case month > current:
			status = "future"
		}
		row := index[month]
		items = append(items, monthPoint{Month: month, Records: row.Records, Status: status, Metrics: values(row.Values)})
	}
	return object{"items": items}, nil
}
