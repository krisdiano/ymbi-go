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

func (s *Service) Trends(ctx context.Context, span domain.Range, groupIDs []string) (object, error) {
	var rows []domain.Summary
	err := s.Store.Read(ctx, func(r domain.Reader) error {
		groups, err := r.Groups()
		if err != nil {
			return err
		}
		ids, err := trendProducts(groups, groupIDs)
		if err != nil {
			return err
		}
		// An empty product filter means unrestricted sales in the repository.
		if len(ids) == 0 {
			return nil
		}
		rows, err = r.ByMonthChannel(domain.Filter{Range: span, IDs: ids})
		return err
	})
	if err != nil {
		return nil, err
	}
	current := time.Now().In(s.Location).Format(module.Month)
	return object{"items": trendMonths(span, rows, current)}, nil
}

type channelTotals struct {
	records int64
	values  domain.Metrics
}

func (t *channelTotals) add(other channelTotals) {
	t.records += other.records
	module.Add(&t.values, other.values)
}

func (t channelTotals) channel(name, kind string) trendChannel {
	return trendChannel{Name: name, Type: kind, Records: t.records, Metrics: values(t.values)}
}

func trendMonths(span domain.Range, rows []domain.Summary, current string) []monthPoint {
	type key struct{ month, channel string }
	index := map[key]channelTotals{}
	names := map[string]bool{}
	for _, row := range rows {
		name := row.Secondary
		if strings.TrimSpace(name) == "" {
			name = "未填写二级渠道"
		}
		if !realChannel(name) {
			continue
		}
		names[name] = true
		k := key{row.Month, name}
		t := index[k]
		t.add(channelTotals{records: row.Records, values: row.Values})
		index[k] = t
	}
	// The union across the full range keeps channel positions stable in zero-filled months.
	ordered := slices.Sorted(maps.Keys(names))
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
		var total channelTotals
		channels := make([]trendChannel, 0, len(ordered)+2)
		for _, name := range ordered {
			t := index[key{month, name}]
			total.add(t)
			channels = append(channels, t.channel(name, "channel"))
		}
		for _, v := range module.VirtualChannels() {
			var sum channelTotals
			for _, name := range ordered {
				if name != v.Exclude {
					sum.add(index[key{month, name}])
				}
			}
			channels = append(channels, sum.channel(v.Name, v.Type))
		}
		items = append(items, monthPoint{Month: month, Records: total.records, Status: status, Metrics: values(total.values), Channels: channels})
	}
	return items
}
