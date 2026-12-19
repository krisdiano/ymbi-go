package module

import (
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/krisdiano/ymbi-go/internal/domain"
)

func ParseMetric(i int, raw string) (decimal.Decimal, error) {
	s := strings.TrimSpace(raw)
	if i%2 == 0 {
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return decimal.Zero, domain.Invalid("数量必须为64位整数。")
		}
		return decimal.NewFromInt(n), nil
	}
	if len(s) > 1024 {
		return decimal.Zero, domain.Invalid("金额过长。")
	}
	n, err := decimal.NewFromString(s)
	if err != nil || n.Exponent() < -2048 || n.Exponent() > 18 || !n.Equal(n.Truncate(2)) || n.Abs().GreaterThanOrEqual(decimal.New(1, 16)) {
		return decimal.Zero, domain.Invalid("金额超出范围或超过两位小数。")
	}
	return n, nil
}

func Add(dst *domain.Metrics, src domain.Metrics) {
	for i, v := range src {
		dst[i] = dst[i].Add(v)
	}
}

type Series [3]domain.Metrics

func (s *Series) Add(other Series) {
	for i, m := range other {
		Add(&s[i], m)
	}
}

func Format(i int, v decimal.Decimal) string { return v.StringFixed(int32(i % 2 * 2)) }
func percent(a, b decimal.Decimal) string {
	return a.Mul(decimal.NewFromInt(100)).DivRound(b, 40).StringFixedBank(2)
}

func Growth(now, base decimal.Decimal) *string {
	if base.IsZero() {
		return nil
	}
	v := percent(now.Sub(base), base.Abs())
	return &v
}

type Comparison struct {
	Current     *string `json:"current"`
	Previous    *string `json:"previous"`
	YearAgo     *string `json:"year_ago"`
	PreviousPct *string `json:"previous_change_pct"`
	YearPct     *string `json:"year_change_pct"`
}

func Compare(i int, s Series, exists [3]bool) Comparison {
	var text [3]*string
	for j, ok := range exists {
		if ok {
			v := Format(i, s[j][i])
			text[j] = &v
		}
	}
	c := Comparison{Current: text[0], Previous: text[1], YearAgo: text[2]}
	if exists[0] && exists[1] {
		c.PreviousPct = Growth(s[0][i], s[1][i])
	}
	if exists[0] && exists[2] {
		c.YearPct = Growth(s[0][i], s[2][i])
	}
	return c
}

type Progress struct {
	Elapsed    int64  `json:"elapsed_days"`
	Total      int64  `json:"total_days"`
	Percentage string `json:"percentage"`
}

func TimeProgress(month, now time.Time) *Progress {
	if month.Format(Month) != now.Format(Month) {
		return nil
	}
	d, n := int64(now.Day()), int64(Last(now).Day())
	return &Progress{d, n, percent(decimal.NewFromInt(d), decimal.NewFromInt(n))}
}

type Evaluation struct {
	Comparison
	Target   string  `json:"target"`
	Pct      *string `json:"achievement_pct"`
	Achieved bool    `json:"achieved"`
	Below    bool    `json:"below_expected"`
}

func Evaluate(i int, s Series, target decimal.Decimal, p *Progress) Evaluation {
	v := s[0][i]
	ok := v.GreaterThanOrEqual(target)
	e := Evaluation{Comparison: Compare(i, s, [3]bool{true, true, true}), Target: Format(i, target), Achieved: ok, Below: !ok}
	if !target.IsZero() {
		v := percent(v, target)
		e.Pct = &v
	} else if ok {
		v := "100.00"
		e.Pct = &v
	}
	if p != nil {
		e.Below = v.Mul(decimal.NewFromInt(p.Total)).LessThan(target.Mul(decimal.NewFromInt(p.Elapsed)))
	}
	return e
}
