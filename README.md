# CampusConnect API (Go)

A REST API for university event registration (events, students and registrations) written in Go with the standard library and MySQL.

CampusConnect started as a LAMP course project (PHP and MySQL). This repository re-implements its back end as a Go service with the guarantees a production API needs: validated input, transactional writes that cannot overbook an event, precise error codes, structured logs and graceful shutdown.

**Full write-up:** [technical report (PDF)](docs/CampusConnect_Go_API_Report.pdf), also as a [Word document](docs/CampusConnect_Go_API_Report.docx).

**Highlights**

- **No overbooking under load.** A registration runs in a transaction that locks the event row (`SELECT … FOR UPDATE`) before counting seats. A test fires 20 simultaneous registrations at a 5-seat event and checks that exactly 5 succeed, against both the in-memory store and a real MariaDB/MySQL database.
- **One behaviour suite, two stores.** `storetest` runs the same tests against `MemoryStore` and `MySQLStore`, so the demo mode and the database behave identically.
- **Clear contract.** Field-level validation errors (400), not found (404), conflicts for duplicate registrations, full events and illegal status changes (409), and wrong methods (405).
- **Production basics.** Structured JSON logs (`log/slog`), panic recovery, 1 MB request limit, strict JSON decoding, server timeouts and graceful shutdown on SIGINT/SIGTERM.
- **No framework.** Go 1.22+ method-aware routing in `net/http`; the only dependency is the MySQL driver.
- **CI.** `go vet`, `gofmt` and race-detector tests against a MySQL 8.4 service container on every push.

## Endpoints

| Method | Path | Description |
|---|---|---|
| GET | `/healthz` | Liveness and database check |
| GET | `/events?category=&from=&to=` | List events, optionally by category and date range (inclusive, `YYYY-MM-DD`) |
| POST | `/events` | Create an event |
| GET | `/events/{id}` | One event, with its count of active registrations |
| GET | `/events/{id}/registrations` | Registrations for an event |
| POST | `/students` | Create a student (G-number id, unique email) |
| GET | `/students/{id}/registrations` | A student's registrations |
| POST | `/registrations` | Register a student for an event |
| PATCH | `/registrations/{id}` | Change status: `Registered → Cancelled / Attended`, `Cancelled → Registered` |

Cancelling frees a seat. Re-activating a cancelled registration needs a free seat. Attendance is final.

## Quick start

```bash
go run ./cmd/api                      # in-memory store with demo data on :8080
```

With MySQL 8.0+ or MariaDB 10.4+:

```bash
mysql -u root -e "CREATE DATABASE campusconnect"
mysql -u root campusconnect < db/schema.sql
mysql -u root campusconnect < db/seed.sql     # optional demo data
CAMPUSCONNECT_DSN="root:@tcp(127.0.0.1:3306)/campusconnect" go run ./cmd/api
```

`ADDR` changes the listen address (default `:8080`).

## Examples

These requests and responses are from a real run in demo mode.

```console
$ curl -s "localhost:8080/events?category=Workshop"
[{"id":1,"name":"Intro to Cloud Computing","category":"Workshop","description":"Hands-on tour of cloud services: virtual machines, storage and managed databases.","date":"2026-12-08","start_time":"14:00","end_time":"16:00","location":"Tech Hub, Room 101","capacity":30,"organizer":"IT Services","registered":2}]

$ curl -si -X POST localhost:8080/registrations -d '{"student_id":"G30000002","event_id":5}'
HTTP/1.1 201 Created
Location: /registrations/6
{"id":6,"student_id":"G30000002","event_id":5,"registered_on":"2026-11-26","status":"Registered"}

$ curl -s -X POST localhost:8080/registrations -d '{"student_id":"G30000003","event_id":5}'
{"error":"event is full"}                                   # 409 Conflict

$ curl -s -X POST localhost:8080/events -d '{"name":"","category":"Party","date":"2027-13-01","start_time":"15:00","end_time":"14:00","capacity":0}'
{"error":"validation failed","fields":{"capacity":"must be between 1 and 100000","category":"must be one of Workshop, Career Fair, Guest Lecture, Networking, Social","date":"must be a date in YYYY-MM-DD format","description":"is required","end_time":"must be after start_time","location":"is required","name":"is required","organizer":"is required"}}

$ curl -s -X PATCH localhost:8080/registrations/6 -d '{"status":"Cancelled"}'
{"id":6,"student_id":"G30000002","event_id":5,"registered_on":"2026-11-26","status":"Cancelled"}
```

Every request is logged as JSON:

```json
{"time":"2026-11-26T07:06:46.5000443-05:00","level":"INFO","msg":"request","method":"POST","path":"/registrations","status":201,"duration_ms":0}
```

## Design

```
cmd/api/                 main: configuration, store selection, HTTP server, graceful shutdown
internal/campus/         domain types, validation, status rules, Store interface
  memory.go              MemoryStore (maps behind a mutex)
  mysql.go               MySQLStore (database/sql, transactions, row locks)
  storetest/             behaviour suite every Store must pass
internal/httpapi/        routes, JSON decoding, error-to-status mapping, logging and recovery middleware
db/                      schema.sql and seed.sql
docs/                    technical report (PDF and Word)
```

Key decisions:

- **Rules live in one place.** Validation and allowed status changes are in `internal/campus`, so both stores and the HTTP layer share them. The database repeats the critical ones as constraints (`UNIQUE (student_id, event_id)`, `CHECK (capacity > 0)`, `CHECK (end_time > start_time)`, foreign keys) as a second line of defence.
- **Lock order prevents deadlocks.** Every write that can change seat counts locks the event row first, then the registration row.
- **Errors are values.** Stores return sentinel errors (`ErrEventFull`, `ErrAlreadyRegistered` …), and one function maps them to status codes. Unknown errors are logged and returned as a generic 500, so internals never leak.
- **Strict input.** Unknown JSON fields, trailing data and bodies over 1 MB are rejected.

```mermaid
erDiagram
    STUDENTS ||--o{ REGISTRATIONS : makes
    EVENTS ||--o{ REGISTRATIONS : receives
    EVENTS {
        bigint id PK
        varchar name
        enum category
        date event_date
        time start_time
        time end_time
        int capacity
    }
    STUDENTS {
        varchar id PK
        varchar email UK
        enum academic_year
    }
    REGISTRATIONS {
        bigint id PK
        varchar student_id FK
        bigint event_id FK
        date registered_on
        enum status
    }
```

## Testing

```bash
go test ./...                       # unit, HTTP and in-memory store tests

# Same store suite against a real database (empty schema required):
mysql -u root -e "CREATE DATABASE campusconnect_test"
mysql -u root campusconnect_test < db/schema.sql
CAMPUSCONNECT_TEST_DSN="root:@tcp(127.0.0.1:3306)/campusconnect_test" go test -count=1 ./...
```

The suite covers validation, every endpoint's success and error paths, the registration lifecycle, duplicate students, inclusive date filters and the concurrent-registration test. It has passed against MariaDB 10.4 locally and MySQL 8.4 in CI.

## Next steps

- Authentication (organisers vs students) and per-route authorisation
- Pagination and an OpenAPI specification
- Container image and a docker-compose file with MySQL
- Request metrics (Prometheus) and tracing

---

Nqobani Masayile · M.S. Information Systems Technology candidate, The George Washington University · [LinkedIn](https://www.linkedin.com/in/nqobani-masayile-264085345)
