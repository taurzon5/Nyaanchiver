package files

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The search queue's budget periods (search_queue_period).
const (
	SearchPeriodDay   = "day"
	SearchPeriodWeek  = "week"
	SearchPeriodMonth = "month"
	SearchPeriodYear  = "year"
)

// SearchPeriods are search_queue_period's values.
var SearchPeriods = []string{SearchPeriodDay, SearchPeriodWeek, SearchPeriodMonth, SearchPeriodYear}

// When an airing episode is picked (airing_pick, decisions/192).
const (
	AiringPickUpgrade = "upgrade"
	AiringPickSweep   = "sweep"
	AiringPickWait    = "wait"
)

// AiringPicks are airing_pick's values.
var AiringPicks = []string{AiringPickUpgrade, AiringPickSweep, AiringPickWait}

// SearchWindow is a span of hours the search queue may search in: From to To, local time, "HH:MM".
// To before From runs past midnight. Days are the weekdays it applies on ("mon".."sun"), empty =
// every day; a window past midnight belongs to the day it starts on.
type SearchWindow struct {
	Days []string `json:"days,omitempty"`
	From string   `json:"from"`
	To   string   `json:"to"`
}

var weekdayNames = []string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}

// ParseClock reads "HH:MM" as minutes after midnight.
func ParseClock(s string) (int, error) {
	h, m, ok := strings.Cut(strings.TrimSpace(s), ":")
	if !ok {
		return 0, fmt.Errorf("%q is not HH:MM", s)
	}
	hh, err1 := strconv.Atoi(h)
	mm, err2 := strconv.Atoi(m)
	if err1 != nil || err2 != nil || hh < 0 || hh > 23 || mm < 0 || mm > 59 {
		return 0, fmt.Errorf("%q is not HH:MM", s)
	}
	return hh*60 + mm, nil
}

// Validate refuses a window the queue couldn't read.
func (w SearchWindow) Validate() error {
	from, err := ParseClock(w.From)
	if err != nil {
		return err
	}
	to, err := ParseClock(w.To)
	if err != nil {
		return err
	}
	if from == to {
		return fmt.Errorf("window %s-%s is empty", w.From, w.To)
	}
	for _, d := range w.Days {
		if !slices.Contains(weekdayNames, strings.ToLower(d)) {
			return fmt.Errorf("unknown day %q: use %s", d, strings.Join(weekdayNames, ", "))
		}
	}
	return nil
}

// Open reports whether t falls in the window.
func (w SearchWindow) Open(t time.Time) bool {
	from, err1 := ParseClock(w.From)
	to, err2 := ParseClock(w.To)
	if err1 != nil || err2 != nil {
		return false
	}
	minute := t.Hour()*60 + t.Minute()
	day := t.Weekday()
	if from < to {
		return minute >= from && minute < to && w.onDay(day)
	}
	// Past midnight: the evening part on its own day, the morning part on the day before's.
	if minute >= from {
		return w.onDay(day)
	}
	return minute < to && w.onDay((day+6)%7)
}

func (w SearchWindow) onDay(d time.Weekday) bool {
	if len(w.Days) == 0 {
		return true
	}
	return slices.ContainsFunc(w.Days, func(s string) bool { return strings.ToLower(s) == weekdayNames[d] })
}

// SearchOpen reports whether the search queue may search at t: any window holds t, or there is none.
func (c *Config) SearchOpen(t time.Time) bool {
	if len(c.SearchQueueWindows) == 0 {
		return true
	}
	for _, w := range c.SearchQueueWindows {
		if w.Open(t) {
			return true
		}
	}
	return false
}

// ValidateProcurement checks the sweep and search queue settings and fills in the defaults of the
// ones that can be empty (period, airing pick). The message is for the user.
//
// A 0 catch-up, keep, budget, queue delay or airing wait is the default, like an empty
// nyaa_sections: PUT /config writes the whole body, and a body from before these settings sends
// none of them. A 0 queue delay would queue every new episode at once; a 0 wait is "sweep".
func (c *Config) ValidateProcurement() string {
	def := DefaultConfig()
	if c.SweepCatchUpDays == 0 {
		c.SweepCatchUpDays = def.SweepCatchUpDays
	}
	if c.SweepKeepDays == 0 {
		c.SweepKeepDays = def.SweepKeepDays
	}
	if c.SearchQueueBudget == 0 {
		c.SearchQueueBudget = def.SearchQueueBudget
	}
	if c.SearchQueueAfterHours == 0 {
		c.SearchQueueAfterHours = def.SearchQueueAfterHours
	}
	if c.AiringWaitHours == 0 {
		c.AiringWaitHours = def.AiringWaitHours
	}
	if c.SweepHour < 0 || c.SweepHour > 23 {
		return "Sweep hour must be between 0 and 23"
	}
	if c.SweepCatchUpDays < 1 || c.SweepCatchUpDays > 60 {
		return "Sweep catch-up days must be between 1 and 60"
	}
	if c.SweepKeepDays < 1 || c.SweepKeepDays > 365 {
		return "Sweep keep days must be between 1 and 365"
	}
	if c.SearchQueueBudget < 1 {
		return "Search queue budget must be at least 1"
	}
	if c.SearchQueuePeriod == "" {
		c.SearchQueuePeriod = SearchPeriodDay
	}
	if !slices.Contains(SearchPeriods, c.SearchQueuePeriod) {
		return "Search queue period must be one of " + strings.Join(SearchPeriods, ", ")
	}
	for _, w := range c.SearchQueueWindows {
		if err := w.Validate(); err != nil {
			return "Search queue window: " + err.Error()
		}
	}
	if c.SearchQueueAfterHours < 1 {
		return "Search queue delay must be at least 1 hour"
	}
	if c.AiringPick == "" {
		c.AiringPick = AiringPickUpgrade
	}
	if !slices.Contains(AiringPicks, c.AiringPick) {
		return "Airing pick must be one of " + strings.Join(AiringPicks, ", ")
	}
	if c.AiringWaitHours < 1 || c.AiringWaitHours > 168 {
		return "Airing wait hours must be between 1 and 168"
	}
	return ""
}

// PeriodLength is the search queue's period as a duration: a month is 30 days, a year 365.
func PeriodLength(period string) time.Duration {
	switch period {
	case SearchPeriodWeek:
		return 7 * 24 * time.Hour
	case SearchPeriodMonth:
		return 30 * 24 * time.Hour
	case SearchPeriodYear:
		return 365 * 24 * time.Hour
	}
	return 24 * time.Hour
}

// PeriodStart is the start of the calendar period holding t, local time: the day, the week (from
// Monday), the month or the year. The budget left counts the searches since it.
func PeriodStart(period string, t time.Time) time.Time {
	y, m, d := t.Date()
	day := time.Date(y, m, d, 0, 0, 0, 0, t.Location())
	switch period {
	case SearchPeriodWeek:
		offset := (int(t.Weekday()) + 6) % 7
		return day.AddDate(0, 0, -offset)
	case SearchPeriodMonth:
		return time.Date(y, m, 1, 0, 0, 0, 0, t.Location())
	case SearchPeriodYear:
		return time.Date(y, 1, 1, 0, 0, 0, 0, t.Location())
	}
	return day
}

// NextPeriodStart is the start of the period after the one holding t.
func NextPeriodStart(period string, t time.Time) time.Time {
	start := PeriodStart(period, t)
	switch period {
	case SearchPeriodWeek:
		return start.AddDate(0, 0, 7)
	case SearchPeriodMonth:
		return start.AddDate(0, 1, 0)
	case SearchPeriodYear:
		return start.AddDate(1, 0, 0)
	}
	return start.AddDate(0, 0, 1)
}
