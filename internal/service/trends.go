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

type trendChannel struct {
	Name    string `json:"name"`
	Type    string `json:"type"`
	Records int64  `json:"records"`
	Metrics object `json:"metrics"`
}

type monthPoint struct {
	Month    string         `json:"month"`
	Records  int64          `json:"records"`
	Status   string         `json:"status"`
	Metrics  object         `json:"metrics"`
	Channels []trendChannel `json:"channels"`
}

func trendProducts(groups []domain.Group, selected []string) ([]string, error) {
	wanted := make(map[string]bool, len(selected))
	for _, id := range selected {
		wanted[id] = true
	}
	products := map[string]bool{}
	for _, g := range groups {
		if len(selected) > 0 && !wanted[g.ID] {
			continue
		}
		delete(wanted, g.ID)
		for _, p := range g.Members {
			products[p.ID] = true
		}
	}
	if len(wanted) > 0 {
		return nil, domain.Invalid("商品组已不存在，请刷新后重新选择。")
	}
	return slices.Sorted(maps.Keys(products)), nil
}

// Resolve group members and read both periods in one consistent transaction.
func (s *Service) trendRows(ctx context.Context, span domain.Range, groupIDs []string, previous *domain.Range) ([]domain.Summary, []domain.Summary, error) {
	var rows, base []domain.Summary
	err := s.Store.Read(ctx, func(r domain.Reader) error {
		groups, err := r.Groups()
		if err != nil {
			return err
		}
		ids, err := trendProducts(groups, groupIDs)
		if err != nil {
			return err
		}
		// An empty product filter would include ungrouped products.
		if len(ids) == 0 {
			return nil
		}
		f := domain.Filter{Range: span, IDs: ids}
		if previous == nil {
			rows, err = r.ByMonthChannel(f)
			return err
		}
		rows, err = r.ByDayChannel(f)
		if err != nil {
			return err
		}
		f.Range = *previous
		base, err = r.ByChannel(f)
		return err
	})
	return rows, base, err
}

type channelTotals struct {
	records int64
	values  domain.Metrics
}

func (t *channelTotals) add(other channelTotals) {
	t.records += other.records
	module.Add(&t.values, other.values)
}

type trendValue struct {
	name, kind string
	channelTotals
}

func (v trendValue) result() trendChannel {
	return trendChannel{Name: v.name, Type: v.kind, Records: v.records, Metrics: values(v.values)}
}

type trendBreakdown map[string]channelTotals

func (b trendBreakdown) add(name string, value channelTotals) {
	t := b[name]
	t.add(value)
	b[name] = t
}

func indexTrends(rows []domain.Summary) (map[string]trendBreakdown, trendBreakdown) {
	index := map[string]trendBreakdown{}
	totals := trendBreakdown{}
	for _, row := range rows {
		name := row.Secondary
		if strings.TrimSpace(name) == "" {
			name = "未填写二级渠道"
		}
		if !realChannel(name) {
			continue
		}
		if index[row.Bucket] == nil {
			index[row.Bucket] = trendBreakdown{}
		}
		t := channelTotals{records: row.Records, values: row.Values}
		index[row.Bucket].add(name, t)
		totals.add(name, t)
	}
	return index, totals
}

// Calculate virtual channels from real channels only. Keep the same row order
// for each bucket so missing dates and channels have explicit zero values.
func (b trendBreakdown) split(names []string) []trendValue {
	rows := make([]trendValue, 1, len(names)+3)
	rows[0] = trendValue{name: "合计", kind: "total"}
	for _, name := range names {
		rows[0].add(b[name])
		rows = append(rows, trendValue{name, "channel", b[name]})
	}
	for _, v := range module.VirtualChannels() {
		var sum channelTotals
		for _, name := range names {
			if name != v.Exclude {
				sum.add(b[name])
			}
		}
		rows = append(rows, trendValue{v.Name, v.Type, sum})
	}
	return rows
}

func trendPoint(bucket trendBreakdown, names []string) (channelTotals, []trendChannel) {
	rows := bucket.split(names)
	channels := make([]trendChannel, 0, len(rows)-1)
	for _, v := range rows[1:] {
		channels = append(channels, v.result())
	}
	return rows[0].channelTotals, channels
}

func (s *Service) Trends(ctx context.Context, span domain.Range, ids []string) (object, error) {
	rows, _, err := s.trendRows(ctx, span, ids, nil)
	if err != nil {
		return nil, err
	}
	index, totals := indexTrends(rows)
	names := slices.Sorted(maps.Keys(totals))
	current := time.Now().In(s.Location).Format(module.Month)
	items := make([]monthPoint, 0, module.Months(span))
	for d := span.Start; !d.After(span.End); d = d.AddDate(0, 1, 0) {
		month := d.Format(module.Month)
		status := "completed"
		switch {
		case month == current:
			status = "current"
		case month > current:
			status = "future"
		}
		total, channels := trendPoint(index[month], names)
		items = append(items, monthPoint{Month: month, Records: total.records, Status: status, Metrics: values(total.values), Channels: channels})
	}
	return object{"items": items}, nil
}

type dayPoint struct {
	Date     string         `json:"date"`
	Records  int64          `json:"records"`
	Metrics  object         `json:"metrics"`
	Channels []trendChannel `json:"channels"`
}

func (s *Service) DailyTrends(ctx context.Context, span domain.Range, ids []string, previous *domain.Range) (object, error) {
	if len(ids) == 0 {
		return nil, domain.Invalid("请至少选择一个商品组。")
	}
	if previous == nil {
		previous = &domain.Range{Start: span.Start.AddDate(0, 0, -module.Days(span)), End: span.Start.AddDate(0, 0, -1)}
	}
	rows, base, err := s.trendRows(ctx, span, ids, previous)
	if err != nil {
		return nil, err
	}
	index, totals := indexTrends(rows)
	_, prior := indexTrends(base)
	// A channel with sales only in the prior period still needs a decline card.
	for name := range prior {
		if _, ok := totals[name]; !ok {
			totals[name] = channelTotals{}
		}
	}
	names := slices.Sorted(maps.Keys(totals))
	now, before := totals.split(names), prior.split(names)
	summary := make([]object, 0, len(now))
	for i, v := range now {
		prev := before[i]
		growth := metrics(func(j int) any { return module.Growth(v.values[j], prev.values[j]) })
		summary = append(summary, object{"name": v.name, "type": v.kind, "metrics": values(v.values), "previous": values(prev.values), "growth": growth})
	}
	items := make([]dayPoint, 0, module.Days(span))
	for d := span.Start; !d.After(span.End); d = d.AddDate(0, 0, 1) {
		date := d.Format(time.DateOnly)
		total, channels := trendPoint(index[date], names)
		items = append(items, dayPoint{Date: date, Records: total.records, Metrics: values(total.values), Channels: channels})
	}
	return object{"previous": object{"start_date": previous.Start.Format(time.DateOnly), "end_date": previous.End.Format(time.DateOnly)}, "items": items, "summary": summary}, nil
}
