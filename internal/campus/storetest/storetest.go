// Package storetest is a behaviour suite that every campus.Store implementation must pass.
package storetest

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/masayilenqobani/campusconnect-api-go/internal/campus"
)

// Run executes the suite. newStore must return an empty store for each call.
func Run(t *testing.T, newStore func(t *testing.T) campus.Store) {
	t.Run("CreateAndGetEvent", func(t *testing.T) { createAndGetEvent(t, newStore(t)) })
	t.Run("ListEventsFilters", func(t *testing.T) { listEventsFilters(t, newStore(t)) })
	t.Run("RegistrationRules", func(t *testing.T) { registrationRules(t, newStore(t)) })
	t.Run("StatusTransitions", func(t *testing.T) { statusTransitions(t, newStore(t)) })
	t.Run("RegistrationLists", func(t *testing.T) { registrationLists(t, newStore(t)) })
	t.Run("DuplicateStudent", func(t *testing.T) { duplicateStudent(t, newStore(t)) })
	t.Run("ConcurrentRegistrationsNeverOverbook", func(t *testing.T) { concurrentRegistrations(t, newStore(t)) })
}

func event(name, category, date string, capacity int) campus.Event {
	return campus.Event{Name: name, Category: category, Description: "Test event", Date: date,
		StartTime: "10:00", EndTime: "11:30", Location: "Room 1", Capacity: capacity, Organizer: "Test team"}
}

func mustEvent(t *testing.T, s campus.Store, e campus.Event) campus.Event {
	t.Helper()
	created, err := s.CreateEvent(context.Background(), e)
	if err != nil {
		t.Fatalf("CreateEvent: %v", err)
	}
	return created
}

func mustStudent(t *testing.T, s campus.Store, n int) string {
	t.Helper()
	id := fmt.Sprintf("G%08d", 40000000+n)
	st := campus.Student{ID: id, Name: fmt.Sprintf("Student %d", n), Email: fmt.Sprintf("student%d@campus.example", n),
		AcademicYear: "Junior"}
	if _, err := s.CreateStudent(context.Background(), st); err != nil {
		t.Fatalf("CreateStudent: %v", err)
	}
	return id
}

func expectErr(t *testing.T, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Fatalf("got error %v, want %v", got, want)
	}
}

func createAndGetEvent(t *testing.T, s campus.Store) {
	ctx := context.Background()
	created := mustEvent(t, s, event("Cloud Workshop", "Workshop", "2027-01-15", 25))
	if created.ID <= 0 {
		t.Fatalf("expected a positive id, got %d", created.ID)
	}
	got, err := s.GetEvent(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Cloud Workshop" || got.Date != "2027-01-15" || got.StartTime != "10:00" || got.EndTime != "11:30" ||
		got.Capacity != 25 || got.Registered != 0 {
		t.Fatalf("unexpected event: %+v", got)
	}
	_, err = s.GetEvent(ctx, created.ID+1000)
	expectErr(t, err, campus.ErrEventNotFound)
}

func listEventsFilters(t *testing.T, s campus.Store) {
	ctx := context.Background()
	mustEvent(t, s, event("B", "Social", "2027-03-01", 10))
	mustEvent(t, s, event("A", "Workshop", "2027-01-10", 10))
	mustEvent(t, s, event("C", "Workshop", "2027-05-20", 10))
	all, err := s.ListEvents(ctx, campus.EventFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 3 || all[0].Name != "A" || all[1].Name != "B" || all[2].Name != "C" {
		t.Fatalf("expected events ordered by date A, B, C, got %+v", all)
	}
	workshops, _ := s.ListEvents(ctx, campus.EventFilter{Category: "Workshop"})
	if len(workshops) != 2 {
		t.Fatalf("expected 2 workshops, got %d", len(workshops))
	}
	window, _ := s.ListEvents(ctx, campus.EventFilter{From: "2027-01-10", To: "2027-03-01"})
	if len(window) != 2 {
		t.Fatalf("expected 2 events in the date window (inclusive), got %d", len(window))
	}
}

func registrationRules(t *testing.T, s campus.Store) {
	ctx := context.Background()
	e := mustEvent(t, s, event("Small seminar", "Guest Lecture", "2027-02-01", 2))
	a, b, c := mustStudent(t, s, 1), mustStudent(t, s, 2), mustStudent(t, s, 3)

	note := "Vegetarian meal"
	reg, err := s.Register(ctx, a, e.ID, &note)
	if err != nil {
		t.Fatal(err)
	}
	if reg.Status != campus.StatusRegistered || reg.SpecialAccommodations == nil || *reg.SpecialAccommodations != note ||
		len(reg.RegisteredOn) != 10 {
		t.Fatalf("unexpected registration: %+v", reg)
	}
	_, err = s.Register(ctx, a, e.ID, nil)
	expectErr(t, err, campus.ErrAlreadyRegistered)
	if _, err := s.Register(ctx, b, e.ID, nil); err != nil {
		t.Fatal(err)
	}
	_, err = s.Register(ctx, c, e.ID, nil)
	expectErr(t, err, campus.ErrEventFull)
	_, err = s.Register(ctx, "G99999999", e.ID, nil)
	expectErr(t, err, campus.ErrStudentNotFound)
	_, err = s.Register(ctx, a, e.ID+1000, nil)
	expectErr(t, err, campus.ErrEventNotFound)

	got, _ := s.GetEvent(ctx, e.ID)
	if got.Registered != 2 {
		t.Fatalf("expected 2 active registrations, got %d", got.Registered)
	}
}

func statusTransitions(t *testing.T, s campus.Store) {
	ctx := context.Background()
	e := mustEvent(t, s, event("One seat", "Workshop", "2027-02-02", 1))
	a, b := mustStudent(t, s, 1), mustStudent(t, s, 2)
	regA, err := s.Register(ctx, a, e.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetStatus(ctx, regA.ID, campus.StatusCancelled); err != nil {
		t.Fatal(err)
	}
	regB, err := s.Register(ctx, b, e.ID, nil)
	if err != nil {
		t.Fatalf("a cancelled registration should free its seat: %v", err)
	}
	_, err = s.SetStatus(ctx, regA.ID, campus.StatusRegistered)
	expectErr(t, err, campus.ErrEventFull)
	attended, err := s.SetStatus(ctx, regB.ID, campus.StatusAttended)
	if err != nil || attended.Status != campus.StatusAttended {
		t.Fatalf("mark attended: %+v, %v", attended, err)
	}
	_, err = s.SetStatus(ctx, regB.ID, campus.StatusCancelled)
	expectErr(t, err, campus.ErrInvalidTransition)
	_, err = s.SetStatus(ctx, regB.ID+1000, campus.StatusCancelled)
	expectErr(t, err, campus.ErrRegistrationNotFound)
}

func registrationLists(t *testing.T, s campus.Store) {
	ctx := context.Background()
	e1 := mustEvent(t, s, event("E1", "Social", "2027-04-01", 10))
	e2 := mustEvent(t, s, event("E2", "Social", "2027-04-02", 10))
	a, b := mustStudent(t, s, 1), mustStudent(t, s, 2)
	for _, r := range []struct {
		student string
		event   int64
	}{{a, e1.ID}, {b, e1.ID}, {a, e2.ID}} {
		if _, err := s.Register(ctx, r.student, r.event, nil); err != nil {
			t.Fatal(err)
		}
	}
	forEvent, err := s.EventRegistrations(ctx, e1.ID)
	if err != nil || len(forEvent) != 2 {
		t.Fatalf("event registrations: %d, %v", len(forEvent), err)
	}
	forStudent, err := s.StudentRegistrations(ctx, a)
	if err != nil || len(forStudent) != 2 {
		t.Fatalf("student registrations: %d, %v", len(forStudent), err)
	}
	_, err = s.StudentRegistrations(ctx, "G99999999")
	expectErr(t, err, campus.ErrStudentNotFound)
	_, err = s.EventRegistrations(ctx, e2.ID+1000)
	expectErr(t, err, campus.ErrEventNotFound)
}

func duplicateStudent(t *testing.T, s campus.Store) {
	ctx := context.Background()
	id := mustStudent(t, s, 1)
	_, err := s.CreateStudent(ctx, campus.Student{ID: id, Name: "Copy", Email: "other@campus.example", AcademicYear: "Senior"})
	expectErr(t, err, campus.ErrStudentExists)
	_, err = s.CreateStudent(ctx, campus.Student{ID: "G49999999", Name: "Copy", Email: "student1@campus.example", AcademicYear: "Senior"})
	expectErr(t, err, campus.ErrStudentExists)
}

// concurrentRegistrations fires 20 simultaneous registrations at an event with 5 seats.
func concurrentRegistrations(t *testing.T, s campus.Store) {
	ctx := context.Background()
	e := mustEvent(t, s, event("Popular talk", "Guest Lecture", "2027-02-20", 5))
	students := make([]string, 20)
	for i := range students {
		students[i] = mustStudent(t, s, i+1)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok, full := 0, 0
	for _, id := range students {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			_, err := s.Register(ctx, id, e.ID, nil)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				ok++
			case errors.Is(err, campus.ErrEventFull):
				full++
			default:
				t.Errorf("unexpected error: %v", err)
			}
		}(id)
	}
	wg.Wait()
	if ok != 5 || full != 15 {
		t.Fatalf("expected 5 registrations and 15 'full' errors, got %d and %d", ok, full)
	}
	got, _ := s.GetEvent(ctx, e.ID)
	if got.Registered != 5 {
		t.Fatalf("event shows %d registrations, want 5", got.Registered)
	}
}
