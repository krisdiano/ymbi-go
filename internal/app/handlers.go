package app

import (
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"github.com/krisdiano/ymbi-go/internal/domain"
	"github.com/krisdiano/ymbi-go/internal/module"
	"github.com/krisdiano/ymbi-go/internal/service"
)

func parseDate(raw, format string) (time.Time, error) {
	d, err := time.Parse(format, raw)
	if err != nil || d.Year() < 1 {
		return time.Time{}, domain.Invalid("日期或月份无效。")
	}
	return d, nil
}

func valid(list []string) bool {
	return list != nil && !slices.ContainsFunc(list, func(s string) bool { return strings.TrimSpace(s) == "" })
}

func (a *API) parseRange(start, end, format string) (domain.Range, error) {
	var span domain.Range
	var err error
	if span.Start, err = parseDate(start, format); err != nil {
		return span, err
	}
	if span.End, err = parseDate(end, format); err != nil {
		return span, err
	}
	if span.End.Before(span.Start) {
		return span, domain.Invalid("开始时间不能晚于结束时间。")
	}
	if format == module.Month {
		span.End = module.Last(span.End)
		if module.Months(span) > a.cfg.Query.Months {
			return span, domain.Invalid("查询月份过多。")
		}
	} else if module.Days(span) > a.cfg.Query.Days {
		return span, domain.Invalid("查询天数过多。")
	}
	return span, nil
}

func (a *API) filter(start, end, format string, ids []string) (domain.Filter, error) {
	var f domain.Filter
	if !valid(ids) || len(ids) > a.cfg.Query.Products {
		return f, domain.Invalid("商品列表无效或超过数量限制。")
	}
	slices.Sort(ids)
	f.IDs = slices.Compact(ids)
	span, err := a.parseRange(start, end, format)
	f.Range = span
	return f, err
}

type dateRangeInput struct {
	Start string `json:"start_date"`
	End   string `json:"end_date"`
}

type comparisonInput struct {
	Previous *dateRangeInput `json:"previous"`
	YearAgo  *dateRangeInput `json:"year_ago"`
}

func (a *API) comparisons(in comparisonInput) (module.PeriodOverrides, error) {
	var custom module.PeriodOverrides
	if in.Previous != nil {
		r, err := a.parseRange(in.Previous.Start, in.Previous.End, time.DateOnly)
		if err != nil {
			return custom, domain.Invalid("环比日期范围无效，%s", err)
		}
		custom.Previous = &r
	}
	if in.YearAgo != nil {
		r, err := a.parseRange(in.YearAgo.Start, in.YearAgo.End, time.DateOnly)
		if err != nil {
			return custom, domain.Invalid("同比日期范围无效，%s", err)
		}
		custom.YearAgo = &r
	}
	return custom, nil
}

func (a *API) analysis(c *gin.Context) (any, error) {
	var in struct {
		Start string   `json:"start_date"`
		End   string   `json:"end_date"`
		IDs   []string `json:"product_ids"`
		Scope string
		comparisonInput
	}
	in.IDs = []string{}
	in.Scope = "default"
	if err := bind(c, &in, 65536); err != nil {
		return nil, err
	}
	f, err := a.filter(in.Start, in.End, time.DateOnly, in.IDs)
	if err != nil {
		return nil, err
	}
	if !slices.Contains([]string{"default", "so", "si"}, in.Scope) {
		return nil, domain.Invalid("筛选口径无效。")
	}
	f.Exclude = module.Excluded(in.Scope)
	custom, err := a.comparisons(in.comparisonInput)
	if err != nil {
		return nil, err
	}
	return a.svc.Analysis(c.Request.Context(), f, custom)
}

func (a *API) trends(c *gin.Context) (any, error) {
	type channel struct {
		Level1 *string `json:"level1"`
		Level2 *string `json:"level2"`
	}
	var in struct {
		Start    string     `json:"start_month"`
		End      string     `json:"end_month"`
		IDs      []string   `json:"product_ids"`
		Channels []*channel `json:"channels"`
	}
	in.IDs = []string{}
	in.Channels = []*channel{}
	if err := bind(c, &in, 65536); err != nil {
		return nil, err
	}
	f, err := a.filter(in.Start, in.End, module.Month, in.IDs)
	if err != nil {
		return nil, err
	}
	if in.Channels == nil {
		return nil, domain.Invalid("渠道列表无效。")
	}
	for _, item := range in.Channels {
		if item == nil {
			return nil, domain.Invalid("渠道不能为空。")
		}
		var ch domain.Channel
		if item.Level1 != nil {
			ch.Primary = *item.Level1
		}
		if item.Level2 != nil {
			ch.Secondary = *item.Level2
		}
		f.Channels = append(f.Channels, ch)
	}
	return a.svc.Trends(c.Request.Context(), f)
}

func (a *API) preview(c *gin.Context) (any, error) {
	var in struct {
		Month string `json:"month"`
		comparisonInput
	}
	if err := bind(c, &in, 16384); err != nil {
		return nil, err
	}
	month, err := parseDate(in.Month, module.Month)
	if err != nil {
		return nil, err
	}
	custom, err := a.comparisons(in.comparisonInput)
	if err != nil {
		return nil, err
	}
	return a.svc.Preview(c.Request.Context(), month, custom)
}

func (a *API) reorderGroups(c *gin.Context) (any, error) {
	var input struct {
		IDs []string `json:"group_ids"`
	}
	if err := bind(c, &input, 1<<20); err != nil {
		return nil, err
	}
	return nil, a.svc.ReorderGroups(c.Request.Context(), input.IDs)
}

func (a *API) saveGroup(c *gin.Context) (any, error) {
	var g domain.Group
	if err := bind(c, &g, 1<<20); err != nil {
		return nil, err
	}
	if strings.TrimSpace(g.Name) == "" || utf8.RuneCountInString(g.Name) > 200 || len(g.Members) == 0 || len(g.Members) > 10000 {
		return nil, domain.Invalid("请填写有效的商品组名称并选择成员。")
	}
	for _, m := range g.Members {
		if strings.TrimSpace(m.ID) == "" {
			return nil, domain.Invalid("商品 ID 不能为空。")
		}
	}
	return a.svc.SaveGroup(c.Request.Context(), g)
}

func (a *API) targets(c *gin.Context) (any, error) {
	month, err := parseDate(c.Query("month"), module.Month)
	if err != nil {
		return nil, err
	}
	return a.svc.Targets(c.Request.Context(), month)
}

func (a *API) saveTargets(c *gin.Context) (any, error) {
	var in struct {
		Month      string          `json:"month"`
		CreateOnly bool            `json:"create_only"`
		Items      []service.Patch `json:"items"`
	}
	if err := bind(c, &in, 1<<20); err != nil {
		return nil, err
	}
	if len(in.Items) > a.cfg.Query.Products*10 {
		return nil, domain.Invalid("目标条数超过上限。")
	}
	month, err := parseDate(in.Month, module.Month)
	if err != nil {
		return nil, err
	}
	return a.svc.SaveTargets(c.Request.Context(), month, in.Items, false, in.CreateOnly)
}
