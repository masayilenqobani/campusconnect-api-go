// Package httpapi exposes the campus Store as a JSON REST API.
package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/masayilenqobani/campusconnect-api-go/internal/campus"
)

type server struct {
	store  campus.Store
	logger *slog.Logger
}

// New returns the API handler with request logging and panic recovery.
func New(store campus.Store, logger *slog.Logger) http.Handler {
	s := &server{store: store, logger: logger}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.health)
	mux.HandleFunc("GET /events", s.listEvents)
	mux.HandleFunc("POST /events", s.createEvent)
	mux.HandleFunc("GET /events/{id}", s.getEvent)
	mux.HandleFunc("GET /events/{id}/registrations", s.eventRegistrations)
	mux.HandleFunc("POST /students", s.createStudent)
	mux.HandleFunc("GET /students/{id}/registrations", s.studentRegistrations)
	mux.HandleFunc("POST /registrations", s.register)
	mux.HandleFunc("PATCH /registrations/{id}", s.updateRegistration)
	return s.recoverPanics(s.logRequests(mux))
}

func (s *server) health(w http.ResponseWriter, r *http.Request) {
	if err := s.store.Ping(r.Context()); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unavailable"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *server) listEvents(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := campus.EventFilter{Category: q.Get("category"), From: q.Get("from"), To: q.Get("to")}
	if err := campus.ValidateFilter(f); err != nil {
		s.fail(w, r, err)
		return
	}
	events, err := s.store.ListEvents(r.Context(), f)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, events)
}

func (s *server) getEvent(w http.ResponseWriter, r *http.Request) {
	id, ok := s.pathID(w, r)
	if !ok {
		return
	}
	e, err := s.store.GetEvent(r.Context(), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, e)
}

func (s *server) createEvent(w http.ResponseWriter, r *http.Request) {
	var e campus.Event
	if !s.decode(w, r, &e) {
		return
	}
	if err := campus.ValidateEvent(e); err != nil {
		s.fail(w, r, err)
		return
	}
	created, err := s.store.CreateEvent(r.Context(), e)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Location", fmt.Sprintf("/events/%d", created.ID))
	writeJSON(w, http.StatusCreated, created)
}

func (s *server) eventRegistrations(w http.ResponseWriter, r *http.Request) {
	id, ok := s.pathID(w, r)
	if !ok {
		return
	}
	regs, err := s.store.EventRegistrations(r.Context(), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, regs)
}

func (s *server) createStudent(w http.ResponseWriter, r *http.Request) {
	var st campus.Student
	if !s.decode(w, r, &st) {
		return
	}
	if err := campus.ValidateStudent(st); err != nil {
		s.fail(w, r, err)
		return
	}
	created, err := s.store.CreateStudent(r.Context(), st)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (s *server) studentRegistrations(w http.ResponseWriter, r *http.Request) {
	regs, err := s.store.StudentRegistrations(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, regs)
}

type registrationRequest struct {
	StudentID             string  `json:"student_id"`
	EventID               int64   `json:"event_id"`
	SpecialAccommodations *string `json:"special_accommodations"`
}

func (s *server) register(w http.ResponseWriter, r *http.Request) {
	var req registrationRequest
	if !s.decode(w, r, &req) {
		return
	}
	if err := campus.ValidateRegistration(req.StudentID, req.EventID, req.SpecialAccommodations); err != nil {
		s.fail(w, r, err)
		return
	}
	reg, err := s.store.Register(r.Context(), req.StudentID, req.EventID, req.SpecialAccommodations)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Location", fmt.Sprintf("/registrations/%d", reg.ID))
	writeJSON(w, http.StatusCreated, reg)
}

func (s *server) updateRegistration(w http.ResponseWriter, r *http.Request) {
	id, ok := s.pathID(w, r)
	if !ok {
		return
	}
	var req struct {
		Status string `json:"status"`
	}
	if !s.decode(w, r, &req) {
		return
	}
	switch req.Status {
	case campus.StatusRegistered, campus.StatusCancelled, campus.StatusAttended:
	default:
		s.fail(w, r, campus.ValidationError{"status": "must be Registered, Cancelled or Attended"})
		return
	}
	reg, err := s.store.SetStatus(r.Context(), id, req.Status)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, reg)
}

// pathID parses the {id} path segment as a positive integer.
func (s *server) pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "id must be a positive integer")
		return 0, false
	}
	return id, true
}

// decode reads exactly one JSON object (max 1 MB) and rejects unknown fields.
func (s *server) decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return false
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "body must contain a single JSON object")
		return false
	}
	return true
}

// fail maps domain errors to HTTP status codes; anything unexpected is a logged 500.
func (s *server) fail(w http.ResponseWriter, r *http.Request, err error) {
	var verr campus.ValidationError
	switch {
	case errors.As(err, &verr):
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "validation failed", "fields": verr})
	case errors.Is(err, campus.ErrEventNotFound), errors.Is(err, campus.ErrStudentNotFound),
		errors.Is(err, campus.ErrRegistrationNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, campus.ErrAlreadyRegistered), errors.Is(err, campus.ErrEventFull),
		errors.Is(err, campus.ErrStudentExists), errors.Is(err, campus.ErrInvalidTransition):
		writeError(w, http.StatusConflict, err.Error())
	default:
		s.logger.Error("request failed", "method", r.Method, "path", r.URL.Path, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

func (s *server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		s.logger.Info("request", "method", r.Method, "path", r.URL.Path, "status", rec.status,
			"duration_ms", time.Since(start).Milliseconds())
	})
}

func (s *server) recoverPanics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				s.logger.Error("panic", "method", r.Method, "path", r.URL.Path, "panic", v)
				writeError(w, http.StatusInternalServerError, "internal server error")
			}
		}()
		next.ServeHTTP(w, r)
	})
}
