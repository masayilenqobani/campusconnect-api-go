package campus

import (
	"context"
	"sort"
	"sync"
	"time"
)

// MemoryStore keeps everything in maps behind one mutex. It backs the unit tests
// and the demo mode, and follows exactly the same rules as MySQLStore.
type MemoryStore struct {
	mu            sync.Mutex
	events        map[int64]Event
	students      map[string]Student
	registrations map[int64]Registration
	nextEventID   int64
	nextRegID     int64
	today         func() string
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		events:        map[int64]Event{},
		students:      map[string]Student{},
		registrations: map[int64]Registration{},
		nextEventID:   1,
		nextRegID:     1,
		today:         func() string { return time.Now().Format("2006-01-02") },
	}
}

func (m *MemoryStore) Ping(context.Context) error { return nil }

func (m *MemoryStore) activeCount(eventID int64) int {
	n := 0
	for _, r := range m.registrations {
		if r.EventID == eventID && r.Status != StatusCancelled {
			n++
		}
	}
	return n
}

func (m *MemoryStore) withCount(e Event) Event {
	e.Registered = m.activeCount(e.ID)
	return e
}

func (m *MemoryStore) ListEvents(_ context.Context, f EventFilter) ([]Event, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Event{}
	for _, e := range m.events {
		if (f.Category != "" && e.Category != f.Category) || (f.From != "" && e.Date < f.From) || (f.To != "" && e.Date > f.To) {
			continue
		}
		out = append(out, m.withCount(e))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Date != out[j].Date {
			return out[i].Date < out[j].Date
		}
		if out[i].StartTime != out[j].StartTime {
			return out[i].StartTime < out[j].StartTime
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func (m *MemoryStore) GetEvent(_ context.Context, id int64) (Event, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.events[id]
	if !ok {
		return Event{}, ErrEventNotFound
	}
	return m.withCount(e), nil
}

func (m *MemoryStore) CreateEvent(_ context.Context, e Event) (Event, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e.ID = m.nextEventID
	e.Registered = 0
	m.nextEventID++
	m.events[e.ID] = e
	return e, nil
}

func (m *MemoryStore) CreateStudent(_ context.Context, s Student) (Student, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.students[s.ID]; ok {
		return Student{}, ErrStudentExists
	}
	for _, other := range m.students {
		if other.Email == s.Email {
			return Student{}, ErrStudentExists
		}
	}
	m.students[s.ID] = s
	return s, nil
}

func (m *MemoryStore) Register(_ context.Context, studentID string, eventID int64, accommodations *string) (Registration, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.events[eventID]
	if !ok {
		return Registration{}, ErrEventNotFound
	}
	if _, ok := m.students[studentID]; !ok {
		return Registration{}, ErrStudentNotFound
	}
	for _, r := range m.registrations {
		if r.StudentID == studentID && r.EventID == eventID {
			return Registration{}, ErrAlreadyRegistered
		}
	}
	if m.activeCount(eventID) >= e.Capacity {
		return Registration{}, ErrEventFull
	}
	r := Registration{ID: m.nextRegID, StudentID: studentID, EventID: eventID, RegisteredOn: m.today(),
		Status: StatusRegistered, SpecialAccommodations: accommodations}
	m.nextRegID++
	m.registrations[r.ID] = r
	return r, nil
}

func (m *MemoryStore) SetStatus(_ context.Context, id int64, status string) (Registration, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.registrations[id]
	if !ok {
		return Registration{}, ErrRegistrationNotFound
	}
	if !CanTransition(r.Status, status) {
		return Registration{}, ErrInvalidTransition
	}
	if status == StatusRegistered && m.activeCount(r.EventID) >= m.events[r.EventID].Capacity {
		return Registration{}, ErrEventFull
	}
	r.Status = status
	m.registrations[id] = r
	return r, nil
}

func (m *MemoryStore) sortedRegistrations(keep func(Registration) bool) []Registration {
	out := []Registration{}
	for _, r := range m.registrations {
		if keep(r) {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (m *MemoryStore) EventRegistrations(_ context.Context, eventID int64) ([]Registration, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.events[eventID]; !ok {
		return nil, ErrEventNotFound
	}
	return m.sortedRegistrations(func(r Registration) bool { return r.EventID == eventID }), nil
}

func (m *MemoryStore) StudentRegistrations(_ context.Context, studentID string) ([]Registration, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.students[studentID]; !ok {
		return nil, ErrStudentNotFound
	}
	return m.sortedRegistrations(func(r Registration) bool { return r.StudentID == studentID }), nil
}
