package campus

import (
	"context"
	"fmt"
)

// Seed loads a small demo data set (the same rows as db/seed.sql).
func Seed(ctx context.Context, s Store) error {
	events := []Event{
		{Name: "Intro to Cloud Computing", Category: "Workshop", Description: "Hands-on tour of cloud services: virtual machines, storage and managed databases.",
			Date: "2026-12-08", StartTime: "14:00", EndTime: "16:00", Location: "Tech Hub, Room 101", Capacity: 30, Organizer: "IT Services"},
		{Name: "Spring Welcome Social", Category: "Social", Description: "Food, music and games to start the spring semester.",
			Date: "2027-01-22", StartTime: "19:00", EndTime: "22:00", Location: "Student Plaza", Capacity: 200, Organizer: "Student Activities"},
		{Name: "Spring Internship Fair", Category: "Career Fair", Description: "Meet employers hiring interns for summer 2027.",
			Date: "2027-02-10", StartTime: "10:00", EndTime: "15:00", Location: "University Center Ballroom", Capacity: 400, Organizer: "Career Services"},
		{Name: "The Ethics of AI", Category: "Guest Lecture", Description: "A practitioner on fairness, privacy and accountability in AI systems.",
			Date: "2027-02-18", StartTime: "18:00", EndTime: "19:30", Location: "Auditorium B", Capacity: 150, Organizer: "School of Business"},
		{Name: "Data and Analytics Meetup", Category: "Networking", Description: "Students and alumni working in data, cloud and security roles.",
			Date: "2027-03-04", StartTime: "17:30", EndTime: "19:30", Location: "Innovation Lab", Capacity: 3, Organizer: "Analytics Club"},
	}
	students := []Student{
		{ID: "G30000001", Name: "Alex Rivera", Email: "alex.rivera@campus.example", AcademicYear: "Junior"},
		{ID: "G30000002", Name: "Jordan Lee", Email: "jordan.lee@campus.example", AcademicYear: "Senior"},
		{ID: "G30000003", Name: "Sam Patel", Email: "sam.patel@campus.example", AcademicYear: "Graduate"},
		{ID: "G30000004", Name: "Taylor Brooks", Email: "taylor.brooks@campus.example", AcademicYear: "Sophomore"},
		{ID: "G30000005", Name: "Morgan Chen", Email: "morgan.chen@campus.example", AcademicYear: "Freshman"},
	}
	ids := make([]int64, len(events))
	for i, e := range events {
		created, err := s.CreateEvent(ctx, e)
		if err != nil {
			return fmt.Errorf("seed event %q: %w", e.Name, err)
		}
		ids[i] = created.ID
	}
	for _, st := range students {
		if _, err := s.CreateStudent(ctx, st); err != nil {
			return fmt.Errorf("seed student %s: %w", st.ID, err)
		}
	}
	note := "Wheelchair access"
	regs := []struct {
		student string
		event   int
		note    *string
	}{
		{"G30000001", 0, nil}, {"G30000002", 0, &note}, {"G30000003", 2, nil},
		{"G30000001", 4, nil}, {"G30000004", 4, nil},
	}
	for _, r := range regs {
		if _, err := s.Register(ctx, r.student, ids[r.event], r.note); err != nil {
			return fmt.Errorf("seed registration %s -> %d: %w", r.student, ids[r.event], err)
		}
	}
	return nil
}
