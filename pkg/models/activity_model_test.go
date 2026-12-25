package models

import "testing"

func TestAttendanceStreak(t *testing.T) {
	record := Attendance{}
	for i, step := range []struct{ day, streak uint }{
		{100, 1}, {100, 1}, {101, 2}, {103, 3}, {105, 1}, {106, 2}, {108, 1}, {111, 1}, {113, 2},
	} {
		if record = record.Next(step.day); record.Streak != step.streak {
			t.Fatalf("step %d (day %d): streak = %d, want %d", i, step.day, record.Streak, step.streak)
		}
	}
	if record.Best != 3 || record.Total != 8 {
		t.Fatalf("record = %+v", record)
	}
	if record.Current(113) != 2 || record.Current(114) != 2 || record.Current(116) != 0 || (Attendance{}).Current(5) != 0 {
		t.Fatal("current streak is wrong")
	}
}
