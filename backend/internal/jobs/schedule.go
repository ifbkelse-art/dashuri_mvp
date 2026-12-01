package jobs

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// IST is the time zone of every "daily HH:MM" schedule.
var IST = time.FixedZone("IST", 5*3600+1800)

// Spec is a parsed Job.Schedule.
type Spec struct {
	Every   time.Duration // "every N min" / "hourly"; 0 for daily
	DailyAt time.Duration // "daily HH:MM": offset from IST midnight
	Daily   bool
}

// tickSlack lets a once-a-minute tick that arrives a little early still run
// an "every 1 min" job.
const tickSlack = 15 * time.Second

// ParseSchedule understands "every N min", "hourly" and "daily HH:MM" (IST).
func ParseSchedule(s string) (Spec, error) {
	s = strings.TrimSpace(s)
	switch {
	case s == "hourly":
		return Spec{Every: time.Hour}, nil
	case strings.HasPrefix(s, "every ") && strings.HasSuffix(s, " min"):
		n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(s, "every "), " min"))
		if err != nil || n < 1 || n > 24*60 {
			return Spec{}, fmt.Errorf("jobs: bad schedule %q", s)
		}
		return Spec{Every: time.Duration(n) * time.Minute}, nil
	case strings.HasPrefix(s, "daily "):
		t, err := time.Parse("15:04", strings.TrimPrefix(s, "daily "))
		if err != nil {
			return Spec{}, fmt.Errorf("jobs: bad schedule %q", s)
		}
		return Spec{Daily: true, DailyAt: time.Duration(t.Hour())*time.Hour + time.Duration(t.Minute())*time.Minute}, nil
	}
	return Spec{}, fmt.Errorf("jobs: bad schedule %q", s)
}

// NotBefore is the latest start time after which the job is due again at
// now: a job whose last start is before it should run.
//   - every N: N (minus a little slack) after the last start;
//   - daily HH:MM: the most recent HH:MM IST at or before now.
func (s Spec) NotBefore(now time.Time) time.Time {
	if !s.Daily {
		return now.Add(-s.Every + tickSlack)
	}
	local := now.In(IST)
	midnight := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, IST)
	at := midnight.Add(s.DailyAt)
	if at.After(now) {
		at = at.AddDate(0, 0, -1)
	}
	return at
}
