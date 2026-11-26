package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/masayilenqobani/campusconnect-api-go/internal/campus"
	"github.com/masayilenqobani/campusconnect-api-go/internal/httpapi"
)

func newServer(t *testing.T) *httptest.Server {
	t.Helper()
	store := campus.NewMemoryStore()
	if err := campus.Seed(context.Background(), store); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(httpapi.New(store, slog.New(slog.NewTextHandler(io.Discard, nil))))
	t.Cleanup(srv.Close)
	return srv
}

func call(t *testing.T, srv *httptest.Server, method, path, body string) (int, map[string]any, []byte) {
	t.Helper()
	req, err := http.NewRequest(method, srv.URL+path, bytes.NewBufferString(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var obj map[string]any
	_ = json.Unmarshal(raw, &obj)
	return resp.StatusCode, obj, raw
}

func TestEndpoints(t *testing.T) {
	srv := newServer(t)
	cases := []struct {
		name, method, path, body string
		want                     int
	}{
		{"health", "GET", "/healthz", "", 200},
		{"list events", "GET", "/events", "", 200},
		{"filter by category", "GET", "/events?category=Workshop&from=2026-12-01&to=2026-12-31", "", 200},
		{"bad category filter", "GET", "/events?category=Party", "", 400},
		{"bad date filter", "GET", "/events?from=12/01/2026", "", 400},
		{"get event", "GET", "/events/1", "", 200},
		{"unknown event", "GET", "/events/999", "", 404},
		{"non-numeric id", "GET", "/events/abc", "", 400},
		{"wrong method", "DELETE", "/events/1", "", 405},
		{"create event", "POST", "/events", `{"name":"Resume Clinic","category":"Workshop","description":"One-to-one resume reviews",
			"date":"2027-01-28","start_time":"13:00","end_time":"15:00","location":"Career Center","capacity":12,"organizer":"Career Services"}`, 201},
		{"invalid event", "POST", "/events", `{"name":"","category":"Party","date":"2027-13-01","start_time":"15:00","end_time":"14:00","capacity":0}`, 400},
		{"unknown field", "POST", "/events", `{"name":"x","colour":"red"}`, 400},
		{"malformed json", "POST", "/events", `{"name":`, 400},
		{"two json objects", "POST", "/registrations", `{"student_id":"G30000005","event_id":1}{}`, 400},
		{"create student", "POST", "/students", `{"id":"G30000009","name":"Riley Kim","email":"riley.kim@campus.example","academic_year":"Junior"}`, 201},
		{"duplicate student", "POST", "/students", `{"id":"G30000001","name":"Copy","email":"copy@campus.example","academic_year":"Junior"}`, 409},
		{"register", "POST", "/registrations", `{"student_id":"G30000005","event_id":1,"special_accommodations":"Sign language interpreter"}`, 201},
		{"register twice", "POST", "/registrations", `{"student_id":"G30000001","event_id":1}`, 409},
		{"unknown student", "POST", "/registrations", `{"student_id":"G99999999","event_id":1}`, 404},
		{"missing fields", "POST", "/registrations", `{}`, 400},
		{"event registrations", "GET", "/events/1/registrations", "", 200},
		{"student registrations", "GET", "/students/G30000001/registrations", "", 200},
		{"unknown student registrations", "GET", "/students/G99999999/registrations", "", 404},
		{"bad status", "PATCH", "/registrations/1", `{"status":"Maybe"}`, 400},
		{"unknown registration", "PATCH", "/registrations/999", `{"status":"Cancelled"}`, 404},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, _, raw := call(t, srv, tc.method, tc.path, tc.body)
			if got != tc.want {
				t.Fatalf("%s %s: status %d, want %d; body %s", tc.method, tc.path, got, tc.want, raw)
			}
		})
	}
}

// The demo "Data and Analytics Meetup" (event 5) has 3 seats and 2 registrations.
func TestRegistrationLifecycle(t *testing.T) {
	srv := newServer(t)
	status, body, _ := call(t, srv, "POST", "/registrations", `{"student_id":"G30000002","event_id":5}`)
	if status != 201 || body["status"] != "Registered" {
		t.Fatalf("register: %d %v", status, body)
	}
	regID := int(body["id"].(float64))

	status, body, _ = call(t, srv, "POST", "/registrations", `{"student_id":"G30000003","event_id":5}`)
	if status != 409 || body["error"] != campus.ErrEventFull.Error() {
		t.Fatalf("expected the event to be full: %d %v", status, body)
	}

	path := "/registrations/" + jsonNumber(regID)
	if status, body, _ = call(t, srv, "PATCH", path, `{"status":"Cancelled"}`); status != 200 || body["status"] != "Cancelled" {
		t.Fatalf("cancel: %d %v", status, body)
	}
	if status, _, _ = call(t, srv, "POST", "/registrations", `{"student_id":"G30000003","event_id":5}`); status != 201 {
		t.Fatalf("the cancelled seat should be free again, got %d", status)
	}
	if status, _, _ = call(t, srv, "PATCH", path, `{"status":"Registered"}`); status != 409 {
		t.Fatalf("re-activating into a full event should conflict, got %d", status)
	}

	_, event, _ := call(t, srv, "GET", "/events/5", "")
	if event["registered"].(float64) != 3 {
		t.Fatalf("event 5 should show 3 active registrations, got %v", event["registered"])
	}
}

func TestResponsesAreJSON(t *testing.T) {
	srv := newServer(t)
	resp, err := http.Get(srv.URL + "/events")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); ct != "application/json" {
		t.Fatalf("Content-Type %q", ct)
	}
	var events []campus.Event
	if err := json.NewDecoder(resp.Body).Decode(&events); err != nil || len(events) != 5 {
		t.Fatalf("decode events: %v (got %d)", err, len(events))
	}
	if events[0].Date > events[len(events)-1].Date {
		t.Fatal("events should be sorted by date")
	}
}

func jsonNumber(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}
