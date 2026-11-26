// Package campus holds the CampusConnect domain: events, students and registrations,
// the rules that govern them, and the Store interface that persists them.
package campus

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Registration statuses.
const (
	StatusRegistered = "Registered"
	StatusCancelled  = "Cancelled"
	StatusAttended   = "Attended"
)

// Categories and AcademicYears are the allowed values, mirrored by ENUM columns in MySQL.
var (
	Categories    = []string{"Workshop", "Career Fair", "Guest Lecture", "Networking", "Social"}
	AcademicYears = []string{"Freshman", "Sophomore", "Junior", "Senior", "Graduate"}
)

// Errors returned by every Store implementation.
var (
	ErrEventNotFound        = errors.New("event not found")
	ErrStudentNotFound      = errors.New("student not found")
	ErrRegistrationNotFound = errors.New("registration not found")
	ErrStudentExists        = errors.New("a student with this id or email already exists")
	ErrAlreadyRegistered    = errors.New("student is already registered for this event")
	ErrEventFull            = errors.New("event is full")
	ErrInvalidTransition    = errors.New("this status change is not allowed")
)

type Event struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Category    string `json:"category"`
	Description string `json:"description"`
	Date        string `json:"date"`
	StartTime   string `json:"start_time"`
	EndTime     string `json:"end_time"`
	Location    string `json:"location"`
	Capacity    int    `json:"capacity"`
	Organizer   string `json:"organizer"`
	Registered  int    `json:"registered"`
}

type Student struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Email        string `json:"email"`
	AcademicYear string `json:"academic_year"`
}

type Registration struct {
	ID                    int64   `json:"id"`
	StudentID             string  `json:"student_id"`
	EventID               int64   `json:"event_id"`
	RegisteredOn          string  `json:"registered_on"`
	Status                string  `json:"status"`
	SpecialAccommodations *string `json:"special_accommodations,omitempty"`
}

// EventFilter narrows ListEvents. Empty fields are ignored; dates are inclusive (YYYY-MM-DD).
type EventFilter struct {
	Category string
	From     string
	To       string
}

// Store persists the domain. MemoryStore and MySQLStore implement it with identical behaviour.
type Store interface {
	Ping(ctx context.Context) error
	ListEvents(ctx context.Context, f EventFilter) ([]Event, error)
	GetEvent(ctx context.Context, id int64) (Event, error)
	CreateEvent(ctx context.Context, e Event) (Event, error)
	CreateStudent(ctx context.Context, s Student) (Student, error)
	Register(ctx context.Context, studentID string, eventID int64, accommodations *string) (Registration, error)
	SetStatus(ctx context.Context, registrationID int64, status string) (Registration, error)
	EventRegistrations(ctx context.Context, eventID int64) ([]Registration, error)
	StudentRegistrations(ctx context.Context, studentID string) ([]Registration, error)
}

// CanTransition reports whether a registration may move between two statuses.
// Attendance is final; a cancelled registration can be re-activated if a seat is free.
func CanTransition(from, to string) bool {
	switch from {
	case StatusRegistered:
		return to == StatusCancelled || to == StatusAttended
	case StatusCancelled:
		return to == StatusRegistered
	default:
		return false
	}
}

// ValidationError maps field names to problems; the HTTP layer returns it as a 400.
type ValidationError map[string]string

func (v ValidationError) Error() string {
	keys := make([]string, 0, len(v))
	for k := range v {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = k + ": " + v[k]
	}
	return "validation failed: " + strings.Join(parts, "; ")
}

func (v ValidationError) orNil() error {
	if len(v) == 0 {
		return nil
	}
	return v
}

func contains(list []string, s string) bool {
	for _, item := range list {
		if item == s {
			return true
		}
	}
	return false
}

func checkLength(v ValidationError, field, value string, max int, required bool) {
	n := len([]rune(strings.TrimSpace(value)))
	switch {
	case required && n == 0:
		v[field] = "is required"
	case n > max:
		v[field] = fmt.Sprintf("must be at most %d characters", max)
	}
}

// ValidateEvent checks a new event before it is stored.
func ValidateEvent(e Event) error {
	v := ValidationError{}
	checkLength(v, "name", e.Name, 100, true)
	checkLength(v, "description", e.Description, 1000, true)
	checkLength(v, "location", e.Location, 150, true)
	checkLength(v, "organizer", e.Organizer, 100, true)
	if !contains(Categories, e.Category) {
		v["category"] = "must be one of " + strings.Join(Categories, ", ")
	}
	if _, err := time.Parse("2006-01-02", e.Date); err != nil {
		v["date"] = "must be a date in YYYY-MM-DD format"
	}
	start, errStart := time.Parse("15:04", e.StartTime)
	end, errEnd := time.Parse("15:04", e.EndTime)
	if errStart != nil {
		v["start_time"] = "must be a time in HH:MM format"
	}
	if errEnd != nil {
		v["end_time"] = "must be a time in HH:MM format"
	}
	if errStart == nil && errEnd == nil && !end.After(start) {
		v["end_time"] = "must be after start_time"
	}
	if e.Capacity < 1 || e.Capacity > 100000 {
		v["capacity"] = "must be between 1 and 100000"
	}
	return v.orNil()
}

var studentIDPattern = regexp.MustCompile(`^G[0-9]{8}$`)

// ValidateStudent checks a new student before it is stored.
func ValidateStudent(s Student) error {
	v := ValidationError{}
	if !studentIDPattern.MatchString(s.ID) {
		v["id"] = "must be a G-number: the letter G followed by 8 digits"
	}
	checkLength(v, "name", s.Name, 100, true)
	if addr, err := mail.ParseAddress(s.Email); err != nil || addr.Address != s.Email || len(s.Email) > 120 {
		v["email"] = "must be a valid email address"
	}
	if !contains(AcademicYears, s.AcademicYear) {
		v["academic_year"] = "must be one of " + strings.Join(AcademicYears, ", ")
	}
	return v.orNil()
}

// ValidateRegistration checks the inputs of a registration request.
func ValidateRegistration(studentID string, eventID int64, accommodations *string) error {
	v := ValidationError{}
	if strings.TrimSpace(studentID) == "" {
		v["student_id"] = "is required"
	}
	if eventID <= 0 {
		v["event_id"] = "must be a positive number"
	}
	if accommodations != nil {
		checkLength(v, "special_accommodations", *accommodations, 500, false)
	}
	return v.orNil()
}

// ValidateFilter checks the optional query parameters of ListEvents.
func ValidateFilter(f EventFilter) error {
	v := ValidationError{}
	if f.Category != "" && !contains(Categories, f.Category) {
		v["category"] = "must be one of " + strings.Join(Categories, ", ")
	}
	for field, value := range map[string]string{"from": f.From, "to": f.To} {
		if value == "" {
			continue
		}
		if _, err := time.Parse("2006-01-02", value); err != nil {
			v[field] = "must be a date in YYYY-MM-DD format"
		}
	}
	return v.orNil()
}
