package files

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
)

func TestSearchWindowOpen(t *testing.T) {
	loc := time.Local
	sat := time.Date(2026, 11, 28, 0, 0, 0, 0, loc) // a Saturday
	at := func(day time.Time, h, m int) time.Time {
		return day.Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute)
	}
	evening := SearchWindow{From: "20:00", To: "02:00", Days: []string{"sat"}}
	cases := []struct {
		w    SearchWindow
		t    time.Time
		want bool
	}{
		{SearchWindow{From: "08:00", To: "12:00"}, at(sat, 8, 0), true},
		{SearchWindow{From: "08:00", To: "12:00"}, at(sat, 12, 0), false},
		{evening, at(sat, 21, 0), true},
		// Past midnight belongs to the day the window starts on.
		{evening, at(sat.AddDate(0, 0, 1), 1, 30), true},
		{evening, at(sat, 1, 30), false},
	}
	for _, c := range cases {
		if got := c.w.Open(c.t); got != c.want {
			t.Errorf("%+v at %v: %v", c.w, c.t, got)
		}
	}
	if (SearchWindow{From: "25:00", To: "01:00"}).Validate() == nil || (SearchWindow{From: "01:00", To: "02:00", Days: []string{"xyz"}}).Validate() == nil {
		t.Error("bad windows validated")
	}
}

func TestValidateProcurementFillsTheDefaults(t *testing.T) {
	c := &Config{}
	if msg := c.ValidateProcurement(); msg != "" {
		t.Fatal(msg)
	}
	if c.SearchQueueBudget != 200 || c.SweepCatchUpDays != 30 || c.SearchQueuePeriod != SearchPeriodDay || c.AiringPick != AiringPickUpgrade {
		t.Fatalf("%+v", c)
	}
	c.AiringPick = "later"
	if c.ValidateProcurement() == "" {
		t.Fatal("unknown airing pick accepted")
	}
}

// Every check rematches the last day's sweeps; older ones stay for the local look until
// sweep_keep_days, then go.
func TestSweepStoreRecentAndKeep(t *testing.T) {
	s := NewSweepStore(filepath.Join(t.TempDir(), SweepsDirName))
	now := time.Now().Truncate(time.Second)
	for i, ago := range []time.Duration{72 * time.Hour, 30 * time.Hour, 2 * time.Hour} {
		run := SweepRun{ReadAt: now.Add(-ago), Rows: []nyaa.Row{{ID: int64(i + 1), Name: "r"}}}
		if err := s.Save(run, 30); err != nil {
			t.Fatal(err)
		}
	}
	rows, readAt, err := s.Recent(now.Add(-24 * time.Hour))
	if err != nil || len(rows) != 1 || rows[0].ID != 3 || !readAt.Equal(now.Add(-2*time.Hour)) {
		t.Fatalf("recent: %+v %v", rows, err)
	}
	if all, _, _ := s.All(); len(all) != 3 {
		t.Fatalf("all: %d", len(all))
	}
	if err := s.Save(SweepRun{ReadAt: now}, 2); err != nil {
		t.Fatal(err)
	}
	if all, _, _ := s.All(); len(all) != 2 {
		t.Fatalf("after keep 2 days: %d rows", len(all))
	}
}
