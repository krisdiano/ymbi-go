package module

import (
	"slices"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/krisdiano/ymbi-go/internal/domain"
)

func date(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.Parse(time.DateOnly, s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestPeriods(t *testing.T) {
	for _, v := range [][5]string{
		{"2026-10-05", "2026-10-08", "2026-10-01", "2026-10-04", "2025-10-08"},
		{"2024-02-01", "2024-02-29", "2024-01-01", "2024-01-31", "2023-02-28"},
		{"2025-01-01", "2025-02-28", "2024-11-01", "2024-12-31", "2024-02-29"},
		{"2024-02-29", "2024-02-29", "2024-02-28", "2024-02-28", "2023-02-28"},
	} {
		p, err := ComparePeriods(domain.Range{Start: date(t, v[0]), End: date(t, v[1])}, PeriodOverrides{})
		if err != nil || !p.Ranges[1].Start.Equal(date(t, v[2])) || !p.Ranges[1].End.Equal(date(t, v[3])) || !p.Ranges[2].End.Equal(date(t, v[4])) {
			t.Errorf("%v: %+v %v", v, p, err)
		}
	}
}

func TestGrowthAndProgress(t *testing.T) {
	n := decimal.NewFromInt
	if Growth(n(2), n(0)) != nil || *Growth(n(-1), n(-2)) != "50.00" || *Growth(n(100005), n(100000)) != "0.00" {
		t.Fatal("growth")
	}
	p := TimeProgress(date(t, "2024-02-01"), date(t, "2024-02-15"))
	if p == nil || p.Percentage != "51.72" || TimeProgress(date(t, "2024-01-01"), date(t, "2024-02-15")) != nil {
		t.Fatal(p)
	}
	var s Series
	s[0][0] = n(15)
	if Evaluate(0, s, n(29), p).Below || !Evaluate(0, s, n(30), p).Below || !Evaluate(0, s, n(29), nil).Below {
		t.Fatal("threshold")
	}
	if *Evaluate(0, s, n(0), p).Pct != "100.00" {
		t.Fatal("zero target")
	}
}

func TestMissingDays(t *testing.T) {
	got := Missing([]string{"2024-02-28", "2024-03-02"})
	if !slices.Equal(got, []string{"2024-02-29", "2024-03-01"}) {
		t.Fatal(got)
	}
}

func TestMoney(t *testing.T) {
	for _, s := range []string{"9999999999999999.99", "-0.01", "1e2", "1.2300000000000000000000"} {
		if _, err := ParseMetric(1, s); err != nil {
			t.Error(s)
		}
	}
	for _, s := range []string{"10000000000000000", "0.001", "-1e-9", "1e2000000"} {
		if _, err := ParseMetric(1, s); err == nil {
			t.Error(s)
		}
	}
}
