package scheduler

import (
	"testing"
	"time"
)

func TestComputeNextCronRun_EveryMinute(t *testing.T) {
	expr := "* * * * *"
	from := time.Date(2025, 1, 1, 10, 0, 0, 0, time.UTC)
	next, err := ComputeNextCronRun(expr, from)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	expected := time.Date(2025, 1, 1, 10, 1, 0, 0, time.UTC)
	if !next.Equal(expected) {
		t.Errorf("expected %v, got %v", expected, next)
	}
}

func TestComputeNextCronRun_SpecificMinute(t *testing.T) {
	expr := "30 * * * *"
	from := time.Date(2025, 1, 1, 10, 0, 0, 0, time.UTC)
	next, err := ComputeNextCronRun(expr, from)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	expected := time.Date(2025, 1, 1, 10, 30, 0, 0, time.UTC)
	if !next.Equal(expected) {
		t.Errorf("expected %v, got %v", expected, next)
	}
}

func TestComputeNextCronRun_SpecificHourAndMinute(t *testing.T) {
	expr := "30 14 * * *"
	from := time.Date(2025, 1, 1, 10, 0, 0, 0, time.UTC)
	next, err := ComputeNextCronRun(expr, from)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	expected := time.Date(2025, 1, 1, 14, 30, 0, 0, time.UTC)
	if !next.Equal(expected) {
		t.Errorf("expected %v, got %v", expected, next)
	}
}

func TestComputeNextCronRun_NextDay(t *testing.T) {
	expr := "30 14 * * *"
	from := time.Date(2025, 1, 1, 15, 0, 0, 0, time.UTC)
	next, err := ComputeNextCronRun(expr, from)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	expected := time.Date(2025, 1, 2, 14, 30, 0, 0, time.UTC)
	if !next.Equal(expected) {
		t.Errorf("expected %v, got %v", expected, next)
	}
}

func TestComputeNextCronRun_SpecificWeekday(t *testing.T) {
	// 0 = Sunday, 1 = Monday, ..., 6 = Saturday
	// 9:30 AM every Monday
	expr := "30 9 * * 1"
	// 2025-01-01 is Wednesday
	from := time.Date(2025, 1, 1, 10, 0, 0, 0, time.UTC)
	next, err := ComputeNextCronRun(expr, from)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Next Monday is 2025-01-06
	expected := time.Date(2025, 1, 6, 9, 30, 0, 0, time.UTC)
	if !next.Equal(expected) {
		t.Errorf("expected %v, got %v", expected, next)
	}
}

func TestComputeNextCronRun_Step(t *testing.T) {
	expr := "*/15 * * * *"
	from := time.Date(2025, 1, 1, 10, 0, 0, 0, time.UTC)
	next, err := ComputeNextCronRun(expr, from)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	expected := time.Date(2025, 1, 1, 10, 15, 0, 0, time.UTC)
	if !next.Equal(expected) {
		t.Errorf("expected %v, got %v", expected, next)
	}
}

func TestComputeNextCronRun_StepFromNonzero(t *testing.T) {
	expr := "*/15 * * * *"
	from := time.Date(2025, 1, 1, 10, 17, 0, 0, time.UTC)
	next, err := ComputeNextCronRun(expr, from)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	expected := time.Date(2025, 1, 1, 10, 30, 0, 0, time.UTC)
	if !next.Equal(expected) {
		t.Errorf("expected %v, got %v", expected, next)
	}
}

func TestComputeNextCronRun_Comma(t *testing.T) {
	expr := "0,30 * * * *"
	from := time.Date(2025, 1, 1, 10, 0, 0, 0, time.UTC)
	next, err := ComputeNextCronRun(expr, from)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	expected := time.Date(2025, 1, 1, 10, 30, 0, 0, time.UTC)
	if !next.Equal(expected) {
		t.Errorf("expected %v, got %v", expected, next)
	}
}

func TestComputeNextCronRun_Range(t *testing.T) {
	expr := "0 9-17 * * *"
	from := time.Date(2025, 1, 1, 8, 0, 0, 0, time.UTC)
	next, err := ComputeNextCronRun(expr, from)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	expected := time.Date(2025, 1, 1, 9, 0, 0, 0, time.UTC)
	if !next.Equal(expected) {
		t.Errorf("expected %v, got %v", expected, next)
	}
}

func TestComputeNextCronRun_InvalidExpr(t *testing.T) {
	_, err := ComputeNextCronRun("invalid", time.Now())
	if err == nil {
		t.Fatal("expected error for invalid expression")
	}
}

func TestComputeNextCronRun_InvalidField(t *testing.T) {
	_, err := ComputeNextCronRun("60 * * * *", time.Now())
	if err == nil {
		t.Fatal("expected error for invalid minute field")
	}
}

func TestComputeNextCronRun_WrapYear(t *testing.T) {
	expr := "0 0 1 1 *"
	from := time.Date(2025, 12, 1, 0, 0, 0, 0, time.UTC)
	next, err := ComputeNextCronRun(expr, from)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	expected := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if !next.Equal(expected) {
		t.Errorf("expected %v, got %v", expected, next)
	}
}

func TestComputeNextCronRun_EmptyExpr(t *testing.T) {
	_, err := ComputeNextCronRun("", time.Now())
	if err == nil {
		t.Fatal("expected error for empty expression")
	}
}

func TestParseCronField_Star(t *testing.T) {
	result, err := parseCronField("*", 0, 59)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 60 {
		t.Errorf("expected 60 values, got %d", len(result))
	}
}

func TestParseCronField_Step(t *testing.T) {
	result, err := parseCronField("*/10", 0, 59)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for _, v := range []int{0, 10, 20, 30, 40, 50} {
		if !result[v] {
			t.Errorf("expected %d to be in result", v)
		}
	}
}
