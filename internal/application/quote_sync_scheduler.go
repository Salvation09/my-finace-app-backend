package application

import (
	"context"
	"time"
)

type QuoteSyncSchedule struct {
	Times []string
}

func DefaultQuoteSyncSchedule() QuoteSyncSchedule {
	return QuoteSyncSchedule{Times: []string{"08:00", "22:00"}}
}

func StartQuoteSyncScheduler(ctx context.Context, service QuoteSyncService, schedule QuoteSyncSchedule, location *time.Location) {
	if location == nil {
		location = time.Local
	}
	go func() {
		for {
			next := nextQuoteSyncTime(time.Now().In(location), schedule, location)
			timer := time.NewTimer(time.Until(next))
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
				_, _ = service.Run(ctx, QuoteSyncInput{Trigger: "scheduled"})
			}
		}
	}()
}

func nextQuoteSyncTime(now time.Time, schedule QuoteSyncSchedule, location *time.Location) time.Time {
	if len(schedule.Times) == 0 {
		schedule = DefaultQuoteSyncSchedule()
	}
	var best time.Time
	for _, value := range schedule.Times {
		parsed, err := time.ParseInLocation("15:04", value, location)
		if err != nil {
			continue
		}
		candidate := time.Date(now.Year(), now.Month(), now.Day(), parsed.Hour(), parsed.Minute(), 0, 0, location)
		if !candidate.After(now) {
			candidate = candidate.AddDate(0, 0, 1)
		}
		if best.IsZero() || candidate.Before(best) {
			best = candidate
		}
	}
	if best.IsZero() {
		return now.Add(24 * time.Hour)
	}
	return best
}
