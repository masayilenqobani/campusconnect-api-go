-- CampusConnect schema (MySQL 8.0+ / MariaDB 10.4+)

CREATE TABLE events (
    id          BIGINT        NOT NULL AUTO_INCREMENT,
    name        VARCHAR(100)  NOT NULL,
    category    ENUM('Workshop', 'Career Fair', 'Guest Lecture', 'Networking', 'Social') NOT NULL,
    description VARCHAR(1000) NOT NULL,
    event_date  DATE          NOT NULL,
    start_time  TIME          NOT NULL,
    end_time    TIME          NOT NULL,
    location    VARCHAR(150)  NOT NULL,
    capacity    INT           NOT NULL,
    organizer   VARCHAR(100)  NOT NULL,
    created_at  TIMESTAMP     NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (id),
    KEY idx_events_date (event_date),
    CONSTRAINT chk_events_capacity CHECK (capacity > 0),
    CONSTRAINT chk_events_times CHECK (end_time > start_time)
) ENGINE = InnoDB DEFAULT CHARSET = utf8mb4 COLLATE = utf8mb4_unicode_ci;

CREATE TABLE students (
    id            VARCHAR(20)  NOT NULL,
    name          VARCHAR(100) NOT NULL,
    email         VARCHAR(120) NOT NULL,
    academic_year ENUM('Freshman', 'Sophomore', 'Junior', 'Senior', 'Graduate') NOT NULL,
    PRIMARY KEY (id),
    UNIQUE KEY uq_students_email (email)
) ENGINE = InnoDB DEFAULT CHARSET = utf8mb4 COLLATE = utf8mb4_unicode_ci;

CREATE TABLE registrations (
    id                     BIGINT       NOT NULL AUTO_INCREMENT,
    student_id             VARCHAR(20)  NOT NULL,
    event_id               BIGINT       NOT NULL,
    registered_on          DATE         NOT NULL,
    status                 ENUM('Registered', 'Cancelled', 'Attended') NOT NULL,
    special_accommodations VARCHAR(500) NULL,
    PRIMARY KEY (id),
    UNIQUE KEY uq_registrations_student_event (student_id, event_id),
    KEY idx_registrations_event_status (event_id, status),
    CONSTRAINT fk_registrations_student FOREIGN KEY (student_id) REFERENCES students (id)
        ON UPDATE CASCADE ON DELETE CASCADE,
    CONSTRAINT fk_registrations_event FOREIGN KEY (event_id) REFERENCES events (id)
        ON UPDATE CASCADE ON DELETE CASCADE
) ENGINE = InnoDB DEFAULT CHARSET = utf8mb4 COLLATE = utf8mb4_unicode_ci;
