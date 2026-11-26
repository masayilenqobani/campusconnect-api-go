-- Demo data (the same rows the in-memory store loads)

INSERT INTO events (name, category, description, event_date, start_time, end_time, location, capacity, organizer) VALUES
('Intro to Cloud Computing', 'Workshop', 'Hands-on tour of cloud services: virtual machines, storage and managed databases.', '2026-12-08', '14:00', '16:00', 'Tech Hub, Room 101', 30, 'IT Services'),
('Spring Welcome Social', 'Social', 'Food, music and games to start the spring semester.', '2027-01-22', '19:00', '22:00', 'Student Plaza', 200, 'Student Activities'),
('Spring Internship Fair', 'Career Fair', 'Meet employers hiring interns for summer 2027.', '2027-02-10', '10:00', '15:00', 'University Center Ballroom', 400, 'Career Services'),
('The Ethics of AI', 'Guest Lecture', 'A practitioner on fairness, privacy and accountability in AI systems.', '2027-02-18', '18:00', '19:30', 'Auditorium B', 150, 'School of Business'),
('Data and Analytics Meetup', 'Networking', 'Students and alumni working in data, cloud and security roles.', '2027-03-04', '17:30', '19:30', 'Innovation Lab', 3, 'Analytics Club');

INSERT INTO students (id, name, email, academic_year) VALUES
('G30000001', 'Alex Rivera', 'alex.rivera@campus.example', 'Junior'),
('G30000002', 'Jordan Lee', 'jordan.lee@campus.example', 'Senior'),
('G30000003', 'Sam Patel', 'sam.patel@campus.example', 'Graduate'),
('G30000004', 'Taylor Brooks', 'taylor.brooks@campus.example', 'Sophomore'),
('G30000005', 'Morgan Chen', 'morgan.chen@campus.example', 'Freshman');

INSERT INTO registrations (student_id, event_id, registered_on, status, special_accommodations)
SELECT r.student_id, e.id, CURRENT_DATE, 'Registered', r.note
FROM (
    SELECT 'G30000001' AS student_id, 'Intro to Cloud Computing' AS event_name, NULL AS note
    UNION ALL SELECT 'G30000002', 'Intro to Cloud Computing', 'Wheelchair access'
    UNION ALL SELECT 'G30000003', 'Spring Internship Fair', NULL
    UNION ALL SELECT 'G30000001', 'Data and Analytics Meetup', NULL
    UNION ALL SELECT 'G30000004', 'Data and Analytics Meetup', NULL
) AS r
JOIN events AS e ON e.name = r.event_name;
