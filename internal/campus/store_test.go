package campus_test

import (
	"context"
	"os"
	"testing"

	"github.com/masayilenqobani/campusconnect-api-go/internal/campus"
	"github.com/masayilenqobani/campusconnect-api-go/internal/campus/storetest"
)

func TestMemoryStore(t *testing.T) {
	storetest.Run(t, func(t *testing.T) campus.Store { return campus.NewMemoryStore() })
}

// TestMySQLStore runs the same suite against a real database. It needs an empty
// database with db/schema.sql loaded, for example:
//
//	CAMPUSCONNECT_TEST_DSN="root:@tcp(127.0.0.1:3306)/campusconnect_test" go test ./...
func TestMySQLStore(t *testing.T) {
	dsn := os.Getenv("CAMPUSCONNECT_TEST_DSN")
	if dsn == "" {
		t.Skip("CAMPUSCONNECT_TEST_DSN not set; skipping MySQL integration tests")
	}
	db, err := campus.OpenMySQL(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	storetest.Run(t, func(t *testing.T) campus.Store {
		for _, table := range []string{"registrations", "events", "students"} {
			if _, err := db.Exec("DELETE FROM " + table); err != nil {
				t.Fatalf("reset %s: %v", table, err)
			}
		}
		return campus.NewMySQLStore(db)
	})
}

func TestValidateEvent(t *testing.T) {
	valid := campus.Event{Name: "Workshop", Category: "Workshop", Description: "d", Date: "2027-01-01",
		StartTime: "09:00", EndTime: "10:00", Location: "Room", Capacity: 10, Organizer: "Team"}
	if err := campus.ValidateEvent(valid); err != nil {
		t.Fatalf("valid event rejected: %v", err)
	}
	cases := map[string]func(e *campus.Event){
		"name":       func(e *campus.Event) { e.Name = "  " },
		"category":   func(e *campus.Event) { e.Category = "Party" },
		"date":       func(e *campus.Event) { e.Date = "2027-02-30" },
		"start_time": func(e *campus.Event) { e.StartTime = "9am" },
		"end_time":   func(e *campus.Event) { e.EndTime = "08:00" },
		"capacity":   func(e *campus.Event) { e.Capacity = 0 },
	}
	for field, mutate := range cases {
		e := valid
		mutate(&e)
		err := campus.ValidateEvent(e)
		verr, ok := err.(campus.ValidationError)
		if !ok || verr[field] == "" {
			t.Errorf("%s: expected a validation error on %q, got %v", field, field, err)
		}
	}
}

func TestValidateStudent(t *testing.T) {
	ok := campus.Student{ID: "G12345678", Name: "Ana", Email: "ana@campus.example", AcademicYear: "Senior"}
	if err := campus.ValidateStudent(ok); err != nil {
		t.Fatalf("valid student rejected: %v", err)
	}
	bad := campus.Student{ID: "12345678", Name: "", Email: "Ana <ana@x>", AcademicYear: "Fifth"}
	verr, isVerr := campus.ValidateStudent(bad).(campus.ValidationError)
	if !isVerr || len(verr) != 4 {
		t.Fatalf("expected 4 field errors, got %v", verr)
	}
}

func TestCanTransition(t *testing.T) {
	allowed := [][2]string{{"Registered", "Cancelled"}, {"Registered", "Attended"}, {"Cancelled", "Registered"}}
	for _, p := range allowed {
		if !campus.CanTransition(p[0], p[1]) {
			t.Errorf("%s -> %s should be allowed", p[0], p[1])
		}
	}
	for _, p := range [][2]string{{"Attended", "Cancelled"}, {"Cancelled", "Attended"}, {"Registered", "Registered"}} {
		if campus.CanTransition(p[0], p[1]) {
			t.Errorf("%s -> %s should be refused", p[0], p[1])
		}
	}
}
