package module

import (
	"time"

	"github.com/krisdiano/ymbi-go/internal/domain"
)

const Month = "2006-01"

func Last(t time.Time) time.Time { return time.Date(t.Year(), t.Month()+1, 0, 0, 0, 0, 0, time.UTC) }
func Days(r domain.Range) int    { return int((r.End.Unix()-r.Start.Unix())/86400) + 1 }
func Months(r domain.Range) int {
	return (r.End.Year()-r.Start.Year())*12 + int(r.End.Month()-r.Start.Month()) + 1
}

func lastYear(t time.Time) time.Time {
	y := t.AddDate(-1, 0, 0)
	if y.Month() != t.Month() {
		return y.AddDate(0, 0, -1)
	}
	return y
}

type Periods struct {
	Rule   string
	Ranges [3]domain.Range
}

// PeriodOverrides contains only the periods explicitly chosen by the user.
type PeriodOverrides struct {
	Previous *domain.Range
	YearAgo  *domain.Range
}

func ComparePeriods(r domain.Range, custom PeriodOverrides) (Periods, error) {
	if r.End.Before(r.Start) {
		return Periods{}, domain.Invalid("开始日期不能晚于结束日期。")
	}
	rule := "equal_days"
	prev := r.Start.AddDate(0, 0, -Days(r))
	end := lastYear(r.End)
	if r.Start.Day() == 1 && r.End.Equal(Last(r.End)) {
		rule = "calendar_month"
		prev = r.Start.AddDate(0, -Months(r), 0)
		end = Last(end)
	}
	previous := domain.Range{Start: prev, End: r.Start.AddDate(0, 0, -1)}
	yearAgo := domain.Range{Start: lastYear(r.Start), End: end}
	if custom.Previous != nil {
		previous = *custom.Previous
		rule = "custom"
	}
	if custom.YearAgo != nil {
		yearAgo = *custom.YearAgo
	}
	if previous.Start.Year() < 1 || yearAgo.Start.Year() < 1 {
		return Periods{}, domain.Invalid("日期过早，无法计算同比或环比。")
	}
	return Periods{rule, [3]domain.Range{r, previous, yearAgo}}, nil
}

// Missing expects distinct ISO dates in ascending order.
func Missing(days []string) []string {
	result := []string{}
	var prev time.Time
	for i, s := range days {
		d, _ := time.Parse(time.DateOnly, s)
		if i > 0 {
			for day := prev.AddDate(0, 0, 1); day.Before(d); day = day.AddDate(0, 0, 1) {
				result = append(result, day.Format(time.DateOnly))
			}
		}
		prev = d
	}
	return result
}

func Excluded(scope string) string {
	switch scope {
	case "so":
		return "京东"
	case "si":
		return "京东（SO）"
	}
	return ""
}
