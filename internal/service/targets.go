package service

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/krisdiano/ymbi-go/internal/domain"
	"github.com/krisdiano/ymbi-go/internal/module"
)

type catalog struct {
	groups []domain.Group
	keys   []domain.TargetKey
	names  map[string]string
	saved  map[domain.TargetKey]domain.Metrics
}

func realChannel(s string) bool {
	v := strings.ToUpper(strings.TrimSpace(s))
	return v != "" && v != "SO" && v != "SI"
}

func loadCatalog(r domain.Reader, dims []domain.Dimension, month time.Time) (catalog, error) {
	c := catalog{names: map[string]string{}, saved: map[domain.TargetKey]domain.Metrics{}}
	targets, err := r.Targets(month)
	if err != nil {
		return c, err
	}
	snapshot, err := r.TargetCatalog(month)
	if err != nil {
		return c, err
	}
	groups, err := r.Groups()
	if err != nil {
		return c, err
	}
	if snapshot != nil {
		c.groups, c.keys = snapshot.Groups, snapshot.Keys
		for _, g := range c.groups {
			c.names[g.ID] = g.Name
		}
		c.orderByGroups(groups)
		for _, t := range targets {
			c.saved[t.TargetKey] = t.Values
		}
		return c, nil
	}
	c.groups = groups
	members := map[domain.Product]string{}
	for _, g := range groups {
		c.names[g.ID] = g.Name
		for _, m := range g.Members {
			members[m] = g.ID
		}
	}
	available := map[domain.TargetKey]bool{}
	for _, v := range dims {
		if id, ok := members[v.Product]; ok && realChannel(v.Secondary) {
			available[domain.TargetKey{Channel: v.Secondary, ID: id}] = true
		}
	}
	for _, t := range targets {
		if !realChannel(t.Channel) {
			continue
		}
		// Preserve a legacy target even when the current group no longer exists.
		if _, ok := c.names[t.ID]; !ok {
			c.names[t.ID] = t.Name
			c.groups = append(c.groups, domain.Group{ID: t.ID, Name: t.Name})
		}
		available[t.TargetKey] = true
		c.saved[t.TargetKey] = t.Values
	}
	c.keys = slices.Collect(maps.Keys(available))
	c.orderByGroups(groups)
	return c, nil
}

// Only the display order comes from today's groups. The snapshot still owns
// historical names, members, channels and targets.
func (c catalog) orderByGroups(live []domain.Group) {
	rank := make(map[string]int, len(live))
	for i, g := range live {
		rank[g.ID] = i
	}
	for _, g := range c.groups {
		if _, ok := rank[g.ID]; !ok {
			rank[g.ID] = len(live)
		}
	}
	compare := func(a, b string) int {
		return cmp.Or(cmp.Compare(rank[a], rank[b]), strings.Compare(c.names[a], c.names[b]), strings.Compare(a, b))
	}
	slices.SortFunc(c.groups, func(a, b domain.Group) int { return compare(a.ID, b.ID) })
	slices.SortFunc(c.keys, func(a, b domain.TargetKey) int {
		if a.Channel != b.Channel {
			return strings.Compare(a.Channel, b.Channel)
		}
		return compare(a.ID, b.ID)
	})
}

func (c catalog) result(keys []domain.TargetKey) object {
	items := []object{}
	for _, k := range keys {
		v, ok := c.saved[k]
		m := metrics(func(i int) any {
			if !ok {
				return nil
			}
			return module.Format(i, v[i])
		})
		items = append(items, object{"channel_level2": k.Channel, "group_id": k.ID, "group_name": c.names[k.ID], "targets": m})
	}
	return object{"items": items}
}

func (s *Service) Targets(ctx context.Context, month time.Time) (object, error) {
	dims, err := s.Store.Dimensions(ctx)
	if err != nil {
		return nil, err
	}
	var c catalog
	var months []string
	err = s.Store.Read(ctx, func(r domain.Reader) error {
		var err error
		c, err = loadCatalog(r, dims, month)
		if err != nil {
			return err
		}
		months, err = r.TargetMonths()
		return err
	})
	if err != nil {
		return nil, err
	}
	result := c.result(c.keys)
	result["month"] = month.Format(module.Month)
	result["available_months"] = months
	return result, nil
}

// Before accepting group edits, pin the legacy month's membership. Retry on
// restart if the process stopped after migrating the target rows.
func (s *Service) InitializeTargetCatalogs(ctx context.Context) error {
	var missing []time.Time
	err := s.Store.Read(ctx, func(r domain.Reader) error {
		var err error
		missing, err = r.MonthsWithoutCatalog()
		return err
	})
	if err != nil || len(missing) == 0 {
		return err
	}
	dims, err := s.Store.Dimensions(ctx)
	if err != nil {
		return err
	}
	return s.Store.Write(ctx, func(w domain.Writer) error {
		for _, month := range missing {
			c, err := loadCatalog(w, dims, month)
			if err != nil {
				return err
			}
			if err = c.freeze(w, month); err != nil {
				return err
			}
		}
		return nil
	})
}

func (c catalog) freeze(w domain.Writer, month time.Time) error {
	return w.SaveTargetCatalog(month, domain.TargetCatalog{Groups: c.groups, Keys: c.keys})
}

type Patch struct {
	Channel string            `json:"channel_level2"`
	ID      string            `json:"group_id"`
	Name    string            `json:"group_name"`
	Targets map[string]string `json:"targets"`
}

func (s *Service) SaveTargets(ctx context.Context, month time.Time, items []Patch, byName, createOnly bool) (object, error) {
	if len(items) == 0 {
		return nil, domain.Invalid("请至少提交一条目标记录。")
	}
	dims, err := s.Store.Dimensions(ctx)
	if err != nil {
		return nil, err
	}
	var c catalog
	inserted := 0
	var changed []domain.TargetKey
	err = s.Store.Write(ctx, func(w domain.Writer) error {
		var err error
		c, err = loadCatalog(w, dims, month)
		if err != nil {
			return err
		}
		if createOnly && len(c.saved) > 0 {
			return domain.Fail("TARGET_MONTH_EXISTS", "该月已有目标，请刷新后查看。")
		}
		if len(c.saved) == 0 {
			if err = c.freeze(w, month); err != nil {
				return err
			}
		}
		ids := map[string][]string{}
		for id, name := range c.names {
			ids[name] = append(ids[name], id)
		}
		available := map[domain.TargetKey]bool{}
		for _, k := range c.keys {
			available[k] = true
		}
		for i, p := range items {
			if byName {
				if len(ids[p.Name]) != 1 {
					return domain.Invalid("第 %d 行商品组不存在或重名。", i+1)
				}
				p.ID = ids[p.Name][0]
			}
			k := domain.TargetKey{Channel: strings.TrimSpace(p.Channel), ID: strings.TrimSpace(p.ID)}
			if !available[k] || c.names[k.ID] != p.Name {
				return domain.Invalid("第 %d 条渠道与商品组不匹配或重复。", i+1)
			}
			delete(available, k)
			v, ok := c.saved[k]
			if len(p.Targets) == 0 || (!ok && len(p.Targets) != 4) {
				return domain.Invalid("首次设置目标时必须填写全部 4 项指标，更新至少填写一项。")
			}
			for key, raw := range p.Targets {
				j := slices.Index(fields[:], key)
				if j < 0 {
					return domain.Invalid("不支持的指标 %s。", key)
				}
				n, err := module.ParseMetric(j, raw)
				if err != nil || n.IsNegative() {
					return domain.Invalid("第 %d 条目标无效，请填写非负数量或金额。", i+1)
				}
				v[j] = n
			}
			if !ok {
				inserted++
			}
			if err = w.SaveTarget(month, domain.Target{TargetKey: k, Name: p.Name, Values: v}); err != nil {
				return err
			}
			c.saved[k] = v
			if !byName {
				changed = append(changed, k)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if byName {
		return object{
			"imported_rows":  len(items),
			"inserted_count": inserted,
			"updated_count":  len(items) - inserted,
			"completed_at":   time.Now().UTC(),
		}, nil
	}
	return c.result(changed), nil
}

// A custom interval can span multiple months or only part of one.
func wholeMonth(span domain.Range) *string {
	if span.Start.Day() != 1 || !span.End.Equal(module.Last(span.Start)) {
		return nil
	}
	month := span.Start.Format(module.Month)
	return &month
}

func (s *Service) Preview(ctx context.Context, month time.Time, custom module.PeriodOverrides) (object, error) {
	periods, err := module.ComparePeriods(domain.Range{Start: month, End: module.Last(month)}, custom)
	if err != nil {
		return nil, err
	}
	dims, err := s.Store.Dimensions(ctx)
	if err != nil {
		return nil, err
	}
	var c catalog
	var data [3][]domain.Summary
	err = s.Store.Read(ctx, func(r domain.Reader) error {
		var err error
		c, err = loadCatalog(r, dims, month)
		if err != nil {
			return err
		}
		if len(c.keys) == 0 || len(c.saved) != len(c.keys) {
			return nil
		}
		for i, span := range periods.Ranges {
			data[i], err = r.ByProduct(domain.Filter{Range: span})
			if err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	progress := module.TimeProgress(month, time.Now().In(s.Location))
	status := "incomplete"
	items := []object{}
	if len(c.keys) == 0 {
		status = "empty"
	} else if len(c.saved) == len(c.keys) {
		status = "ready"
		items = c.preview(data, progress)
	}
	dates := object{}
	for i, key := range []string{"current", "previous", "year_ago"} {
		span := periods.Ranges[i]
		dates[key] = object{"start_date": span.Start.Format(time.DateOnly), "end_date": span.End.Format(time.DateOnly)}
	}
	return object{
		"periods":        dates,
		"status":         status,
		"month":          month.Format(module.Month),
		"previous_month": wholeMonth(periods.Ranges[1]),
		"year_ago_month": wholeMonth(periods.Ranges[2]),
		"total_count":    len(c.keys),
		"unset_count":    len(c.keys) - len(c.saved),
		"items":          items,
		"time_progress":  progress,
	}, nil
}

func (c catalog) preview(data [3][]domain.Summary, p *module.Progress) []object {
	members := map[domain.Product]string{}
	for _, g := range c.groups {
		for _, m := range g.Members {
			members[m] = g.ID
		}
	}
	totals := map[domain.TargetKey]module.Series{}
	for i, rows := range data {
		for _, v := range rows {
			k := domain.TargetKey{ID: members[v.Product], Channel: v.Secondary}
			sum := totals[k]
			module.Add(&sum[i], v.Values)
			totals[k] = sum
		}
	}
	items := []object{}
	for _, g := range c.groups {
		channels := []object{}
		var so, si module.Series
		var soTarget, siTarget domain.Metrics
		add := func(label string, kind string, sum module.Series, t domain.Metrics) {
			m := metrics(func(i int) any { return module.Evaluate(i, sum, t[i], p) })
			channels = append(channels, object{
				"name":    label,
				"type":    kind,
				"metrics": m,
			})
		}
		for _, k := range c.keys {
			if k.ID != g.ID {
				continue
			}
			sum, t := totals[k], c.saved[k]
			add(k.Channel, "channel", sum, t)
			if k.Channel != module.Excluded("so") {
				so.Add(sum)
				module.Add(&soTarget, t)
			}
			if k.Channel != module.Excluded("si") {
				si.Add(sum)
				module.Add(&siTarget, t)
			}
		}
		if len(channels) == 0 {
			continue
		}
		add("SO", "so", so, soTarget)
		add("SI", "si", si, siTarget)
		items = append(items, object{"id": g.ID, "name": g.Name, "channels": channels})
	}
	return items
}
