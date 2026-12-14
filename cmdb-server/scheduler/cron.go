package scheduler

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

type compiledCron struct {
	minute     map[int]bool
	hour       map[int]bool
	dayOfMonth map[int]bool
	month      map[int]bool
	dayOfWeek  map[int]bool
}

func parseCronField(field string, minVal, maxVal int) (map[int]bool, error) {
	result := map[int]bool{}
	parts := strings.Split(field, ",")
	for _, part := range parts {
		part = strings.TrimSpace(part)
		step := 1
		if strings.Contains(part, "/") {
			sp := strings.SplitN(part, "/", 2)
			part = sp[0]
			step, _ = strconv.Atoi(sp[1])
		}
		var start, end int
		if part == "*" {
			start = minVal
			end = maxVal
		} else if strings.Contains(part, "-") {
			sp := strings.SplitN(part, "-", 2)
			start, _ = strconv.Atoi(sp[0])
			end, _ = strconv.Atoi(sp[1])
		} else {
			start, _ = strconv.Atoi(part)
			end = start
		}
		if step < 1 {
			step = 1
		}
		for i := start; i <= end; i += step {
			result[i] = true
		}
	}
	return result, nil
}

func compileCron(expr string) (*compiledCron, error) {
	fields := strings.Fields(expr)
	if len(fields) == 6 {
		fields = fields[1:]
	} else if len(fields) != 5 {
		return nil, fmt.Errorf("cron expression must have 5 or 6 fields, got %d", len(fields))
	}
	cc := &compiledCron{}
	var err error
	cc.minute, err = parseCronField(fields[0], 0, 59)
	if err != nil {
		return nil, fmt.Errorf("minute: %w", err)
	}
	cc.hour, err = parseCronField(fields[1], 0, 23)
	if err != nil {
		return nil, fmt.Errorf("hour: %w", err)
	}
	cc.dayOfMonth, err = parseCronField(fields[2], 1, 31)
	if err != nil {
		return nil, fmt.Errorf("dayOfMonth: %w", err)
	}
	cc.month, err = parseCronField(fields[3], 1, 12)
	if err != nil {
		return nil, fmt.Errorf("month: %w", err)
	}
	cc.dayOfWeek, err = parseCronField(fields[4], 0, 6)
	if err != nil {
		return nil, fmt.Errorf("dayOfWeek: %w", err)
	}
	return cc, nil
}

func ComputeNextCronRun(expr string, from time.Time) (time.Time, error) {
	cc, err := compileCron(expr)
	if err != nil {
		return time.Time{}, err
	}
	start := from.Truncate(time.Minute).Add(time.Minute)
	for d := 0; d < 366*24*60; d++ {
		t := start.Add(time.Duration(d) * time.Minute)
		if cc.month[int(t.Month())] &&
			cc.dayOfMonth[t.Day()] &&
			cc.dayOfWeek[int(t.Weekday())] &&
			cc.hour[t.Hour()] &&
			cc.minute[t.Minute()] {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("no matching time found within 1 year")
}
