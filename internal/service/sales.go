package service

import (
	"context"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/krisdiano/ymbi-go/internal/domain"
	"github.com/krisdiano/ymbi-go/internal/module"
)

type Service struct {
	Store    domain.Store
	Location *time.Location
}

type object = map[string]any

var fields = [4]string{"net_valid_quantity", "net_valid_amount", "net_delivered_quantity", "net_delivered_amount"}

func metrics(fn func(int) any) object {
	out := object{}
	for i, k := range fields {
		out[k] = fn(i)
	}
	return out
}

func values(m domain.Metrics) object {
	return metrics(func(i int) any { return module.Format(i, m[i]) })
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func names(dims []domain.Dimension) map[string]string {
	out := map[string]string{}
	for _, v := range dims {
		out[v.ID] = max(out[v.ID], v.Name)
	}
	return out
}

func products(names map[string]string) []object {
	out := []object{}
	for _, id := range slices.Sorted(maps.Keys(names)) {
		out = append(out, object{"id": id, "name": names[id]})
	}
	return out
}

func (s *Service) Overview(ctx context.Context) (object, error) {
	var days []string
	var count int64
	err := s.Store.Read(ctx, func(r domain.Reader) error { var err error; days, count, err = r.Dates(); return err })
	if err != nil {
		return nil, err
	}
	var first, last any
	if len(days) > 0 {
		first = days[0]
		last = days[len(days)-1]
	}
	missing := module.Missing(days)
	return object{
		"total_records":      count,
		"earliest_date":      first,
		"latest_date":        last,
		"missing_dates":      missing,
		"missing_date_count": len(missing),
	}, nil
}

type history struct {
	data    module.Series
	present [3]bool
}

func (h *history) add(i int, v domain.Metrics) { module.Add(&h.data[i], v); h.present[i] = true }
func (h history) compare() object {
	return metrics(func(i int) any { return module.Compare(i, h.data, h.present) })
}

type breakdown struct {
	history
	details map[string]*history
}

func channelOrder(a, b domain.Channel) int {
	if a.Primary != b.Primary {
		return strings.Compare(a.Primary, b.Primary)
	}
	return strings.Compare(a.Secondary, b.Secondary)
}

func (s *Service) Analysis(ctx context.Context, f domain.Filter, custom module.PeriodOverrides) (object, error) {
	periods, err := module.ComparePeriods(f.Range, custom)
	if err != nil {
		return nil, err
	}
	var data [3][]domain.Summary
	var days [3]int64
	err = s.Store.Read(ctx, func(r domain.Reader) error {
		for i, span := range periods.Ranges {
			f.Range = span
			var err error
			if days[i], err = r.Coverage(f); err != nil {
				return err
			}
			if data[i], err = r.ByProduct(f); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	labels := map[string]string{}
	coverage := object{}
	var total history
	groups := map[domain.Channel]*breakdown{}
	for i, key := range []string{"current", "previous", "year_ago"} {
		span := periods.Ranges[i]
		var count int64
		for _, v := range data[i] {
			labels[v.ID] = v.Name
			count += v.Records
			total.add(i, v.Values)
			row := groups[v.Channel]
			if row == nil {
				row = &breakdown{details: map[string]*history{}}
				groups[v.Channel] = row
			}
			row.add(i, v.Values)
			if row.details[v.ID] == nil {
				row.details[v.ID] = &history{}
			}
			row.details[v.ID].add(i, v.Values)
		}
		coverage[key] = object{
			"start_date":    span.Start.Format(time.DateOnly),
			"end_date":      span.End.Format(time.DateOnly),
			"expected_days": module.Days(span),
			"covered_days":  days[i],
			"records":       count,
		}
	}
	rows := []object{}
	for _, ch := range slices.SortedFunc(maps.Keys(groups), channelOrder) {
		g := groups[ch]
		details := []object{}
		for _, id := range slices.Sorted(maps.Keys(g.details)) {
			details = append(details, object{"product": domain.Product{ID: id, Name: labels[id]}, "metrics": g.details[id].compare()})
		}
		rows = append(rows, object{
			"channel":  channelInfo(ch),
			"metrics":  g.compare(),
			"products": details,
		})
	}
	return object{
		"comparison_rule": periods.Rule,
		"periods":         coverage,
		"summary":         total.compare(),
		"channels":        rows,
	}, nil
}
