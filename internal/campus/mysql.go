package campus

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
)

// MySQLStore persists the domain in MySQL / MariaDB (schema in db/schema.sql).
// Registrations run in transactions that lock the event row, so two requests can
// never take the last seat at the same time.
type MySQLStore struct {
	db *sql.DB
}

func NewMySQLStore(db *sql.DB) *MySQLStore { return &MySQLStore{db: db} }

// OpenMySQL opens a connection pool and checks that the database answers.
func OpenMySQL(ctx context.Context, dsn string) (*sql.DB, error) {
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(10)
	db.SetMaxIdleConns(10)
	db.SetConnMaxLifetime(30 * time.Minute)
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil {
		db.Close()
		return nil, fmt.Errorf("connect to MySQL: %w", err)
	}
	return db, nil
}

const eventColumns = `e.id, e.name, e.category, e.description, DATE_FORMAT(e.event_date, '%Y-%m-%d'),
	TIME_FORMAT(e.start_time, '%H:%i'), TIME_FORMAT(e.end_time, '%H:%i'), e.location, e.capacity, e.organizer,
	(SELECT COUNT(*) FROM registrations r WHERE r.event_id = e.id AND r.status <> 'Cancelled')`

const registrationColumns = `id, student_id, event_id, DATE_FORMAT(registered_on, '%Y-%m-%d'), status, special_accommodations`

type scanner interface{ Scan(dest ...any) error }

func scanEvent(row scanner) (Event, error) {
	var e Event
	err := row.Scan(&e.ID, &e.Name, &e.Category, &e.Description, &e.Date, &e.StartTime, &e.EndTime,
		&e.Location, &e.Capacity, &e.Organizer, &e.Registered)
	return e, err
}

func scanRegistration(row scanner) (Registration, error) {
	var r Registration
	var acc sql.NullString
	err := row.Scan(&r.ID, &r.StudentID, &r.EventID, &r.RegisteredOn, &r.Status, &acc)
	if acc.Valid {
		r.SpecialAccommodations = &acc.String
	}
	return r, err
}

func isMySQLError(err error, number uint16) bool {
	var myErr *mysql.MySQLError
	return errors.As(err, &myErr) && myErr.Number == number
}

func (s *MySQLStore) Ping(ctx context.Context) error { return s.db.PingContext(ctx) }

func (s *MySQLStore) ListEvents(ctx context.Context, f EventFilter) ([]Event, error) {
	var where []string
	var args []any
	if f.Category != "" {
		where, args = append(where, "e.category = ?"), append(args, f.Category)
	}
	if f.From != "" {
		where, args = append(where, "e.event_date >= ?"), append(args, f.From)
	}
	if f.To != "" {
		where, args = append(where, "e.event_date <= ?"), append(args, f.To)
	}
	query := "SELECT " + eventColumns + " FROM events e"
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += " ORDER BY e.event_date, e.start_time, e.id"
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Event{}
	for rows.Next() {
		e, err := scanEvent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *MySQLStore) GetEvent(ctx context.Context, id int64) (Event, error) {
	e, err := scanEvent(s.db.QueryRowContext(ctx, "SELECT "+eventColumns+" FROM events e WHERE e.id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return Event{}, ErrEventNotFound
	}
	return e, err
}

func (s *MySQLStore) CreateEvent(ctx context.Context, e Event) (Event, error) {
	res, err := s.db.ExecContext(ctx, `INSERT INTO events
		(name, category, description, event_date, start_time, end_time, location, capacity, organizer)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		e.Name, e.Category, e.Description, e.Date, e.StartTime, e.EndTime, e.Location, e.Capacity, e.Organizer)
	if err != nil {
		return Event{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Event{}, err
	}
	return s.GetEvent(ctx, id)
}

func (s *MySQLStore) CreateStudent(ctx context.Context, st Student) (Student, error) {
	_, err := s.db.ExecContext(ctx, `INSERT INTO students (id, name, email, academic_year) VALUES (?, ?, ?, ?)`,
		st.ID, st.Name, st.Email, st.AcademicYear)
	if isMySQLError(err, 1062) {
		return Student{}, ErrStudentExists
	}
	return st, err
}

// inTx runs fn in a transaction and rolls back unless fn succeeds.
func (s *MySQLStore) inTx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

// lockEvent locks the event row and returns its capacity and current active registrations.
func lockEvent(ctx context.Context, tx *sql.Tx, eventID int64) (capacity, active int, err error) {
	err = tx.QueryRowContext(ctx, "SELECT capacity FROM events WHERE id = ? FOR UPDATE", eventID).Scan(&capacity)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, 0, ErrEventNotFound
	}
	if err != nil {
		return 0, 0, err
	}
	err = tx.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM registrations WHERE event_id = ? AND status <> 'Cancelled'", eventID).Scan(&active)
	return capacity, active, err
}

func (s *MySQLStore) Register(ctx context.Context, studentID string, eventID int64, accommodations *string) (Registration, error) {
	var id int64
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		capacity, active, err := lockEvent(ctx, tx, eventID)
		if err != nil {
			return err
		}
		var exists int
		err = tx.QueryRowContext(ctx, "SELECT 1 FROM students WHERE id = ?", studentID).Scan(&exists)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrStudentNotFound
		}
		if err != nil {
			return err
		}
		err = tx.QueryRowContext(ctx, "SELECT 1 FROM registrations WHERE student_id = ? AND event_id = ?",
			studentID, eventID).Scan(&exists)
		if err == nil {
			return ErrAlreadyRegistered
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if active >= capacity {
			return ErrEventFull
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO registrations
			(student_id, event_id, registered_on, status, special_accommodations)
			VALUES (?, ?, CURRENT_DATE, 'Registered', ?)`, studentID, eventID, accommodations)
		if isMySQLError(err, 1062) {
			return ErrAlreadyRegistered
		}
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	if err != nil {
		return Registration{}, err
	}
	return s.getRegistration(ctx, id)
}

func (s *MySQLStore) SetStatus(ctx context.Context, id int64, status string) (Registration, error) {
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		var eventID int64
		err := tx.QueryRowContext(ctx, "SELECT event_id FROM registrations WHERE id = ?", id).Scan(&eventID)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrRegistrationNotFound
		}
		if err != nil {
			return err
		}
		// Lock the event before the registration (same order as Register) to avoid deadlocks.
		capacity, active, err := lockEvent(ctx, tx, eventID)
		if err != nil {
			return err
		}
		var current string
		if err := tx.QueryRowContext(ctx, "SELECT status FROM registrations WHERE id = ? FOR UPDATE", id).Scan(&current); err != nil {
			return err
		}
		if !CanTransition(current, status) {
			return ErrInvalidTransition
		}
		if status == StatusRegistered && active >= capacity {
			return ErrEventFull
		}
		_, err = tx.ExecContext(ctx, "UPDATE registrations SET status = ? WHERE id = ?", status, id)
		return err
	})
	if err != nil {
		return Registration{}, err
	}
	return s.getRegistration(ctx, id)
}

func (s *MySQLStore) getRegistration(ctx context.Context, id int64) (Registration, error) {
	r, err := scanRegistration(s.db.QueryRowContext(ctx, "SELECT "+registrationColumns+" FROM registrations WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return Registration{}, ErrRegistrationNotFound
	}
	return r, err
}

func (s *MySQLStore) listRegistrations(ctx context.Context, where string, arg any) ([]Registration, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+registrationColumns+" FROM registrations WHERE "+where+" ORDER BY id", arg)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Registration{}
	for rows.Next() {
		r, err := scanRegistration(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *MySQLStore) EventRegistrations(ctx context.Context, eventID int64) ([]Registration, error) {
	if _, err := s.GetEvent(ctx, eventID); err != nil {
		return nil, err
	}
	return s.listRegistrations(ctx, "event_id = ?", eventID)
}

func (s *MySQLStore) StudentRegistrations(ctx context.Context, studentID string) ([]Registration, error) {
	var exists int
	err := s.db.QueryRowContext(ctx, "SELECT 1 FROM students WHERE id = ?", studentID).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrStudentNotFound
	}
	if err != nil {
		return nil, err
	}
	return s.listRegistrations(ctx, "student_id = ?", studentID)
}
