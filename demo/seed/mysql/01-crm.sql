-- Demo data for the CRM connection: runs once, on an empty demo-mysql volume.
-- MYSQL_USER demo / demo is created by the image; demo_ro below is read only.

CREATE TABLE companies (
    id         BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    name       VARCHAR(120) NOT NULL,
    industry   VARCHAR(60) NOT NULL,
    country    CHAR(2) NOT NULL,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE contacts (
    id         BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    company_id BIGINT UNSIGNED NOT NULL,
    name       VARCHAR(120) NOT NULL,
    email      VARCHAR(160) NOT NULL,
    title      VARCHAR(80) NOT NULL,
    phone      VARCHAR(40),
    CONSTRAINT fk_contacts_company FOREIGN KEY (company_id) REFERENCES companies (id)
);

CREATE TABLE deals (
    id          BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    company_id  BIGINT UNSIGNED NOT NULL,
    name        VARCHAR(120) NOT NULL,
    stage       VARCHAR(30) NOT NULL,
    value_cents INT NOT NULL,
    closes_on   DATE,
    CONSTRAINT fk_deals_company FOREIGN KEY (company_id) REFERENCES companies (id)
);

CREATE TABLE activities (
    id          BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    contact_id  BIGINT UNSIGNED NOT NULL,
    kind        VARCHAR(30) NOT NULL,
    note        TEXT NOT NULL,
    happened_at DATETIME NOT NULL,
    CONSTRAINT fk_activities_contact FOREIGN KEY (contact_id) REFERENCES contacts (id)
);

INSERT INTO companies (name, industry, country) VALUES
    ('Melaio', 'Software', 'VN'),
    ('Saigon Logistics', 'Logistics', 'VN'),
    ('Hanoi Fintech', 'Finance', 'VN'),
    ('Blue Wave Retail', 'Retail', 'VN'),
    ('Northwind Studio', 'Design', 'US'),
    ('Kumo Labs', 'Software', 'JP'),
    ('Roma Foods', 'Food', 'IT'),
    ('Carter & Co', 'Consulting', 'US');

INSERT INTO contacts (company_id, name, email, title, phone) VALUES
    (1, 'Linh Nguyen', 'linh@melaio.example', 'CTO', '+84 90 111 2222'),
    (1, 'Minh Tran', 'minh@melaio.example', 'Head of Data', '+84 90 333 4444'),
    (2, 'An Pham', 'an@saigonlog.example', 'Operations Manager', '+84 91 555 6666'),
    (2, 'Huy Le', 'huy@saigonlog.example', 'Procurement', NULL),
    (3, 'Mai Vo', 'mai@hanoifin.example', 'Risk Lead', '+84 92 777 8888'),
    (4, 'Nam Dang', 'nam@bluewave.example', 'Buyer', NULL),
    (5, 'Emma Wilson', 'emma@northwind.example', 'Creative Director', '+1 415 555 0101'),
    (5, 'Liam Carter', 'liam@northwind.example', 'Producer', NULL),
    (6, 'Kenji Sato', 'kenji@kumo.example', 'Engineering Manager', '+81 3 5555 0202'),
    (7, 'Sofia Rossi', 'sofia@roma.example', 'Owner', '+39 06 5555 0303'),
    (8, 'Grace Lee', 'grace@carter.example', 'Partner', '+1 212 555 0404'),
    (3, 'Bao Nguyen', 'bao@hanoifin.example', 'Analyst', NULL);

INSERT INTO deals (company_id, name, stage, value_cents, closes_on) VALUES
    (1, 'Annual platform licence', 'won', 4800000, '2026-10-15'),
    (2, 'Warehouse analytics pilot', 'negotiation', 1250000, '2026-12-20'),
    (3, 'Risk dashboard rollout', 'proposal', 3200000, '2027-01-31'),
    (4, 'Retail BI workshop', 'won', 900000, '2026-09-30'),
    (5, 'Design system audit', 'lost', 650000, '2026-08-01'),
    (6, 'Data platform migration', 'negotiation', 5600000, '2027-03-15'),
    (7, 'Menu analytics', 'proposal', 720000, '2026-12-05'),
    (8, 'Consulting retainer', 'won', 1800000, '2026-11-01'),
    (1, 'Extra seats', 'proposal', 550000, '2026-12-12'),
    (2, 'Fleet tracking add-on', 'negotiation', 1400000, '2027-02-28');

INSERT INTO activities (contact_id, kind, note, happened_at) VALUES
    (1, 'call', 'Walked through the new query editor.', NOW() - INTERVAL 9 DAY),
    (2, 'email', 'Sent the security questionnaire.', NOW() - INTERVAL 8 DAY),
    (3, 'meeting', 'Demoed the warehouse browser.', NOW() - INTERVAL 7 DAY),
    (5, 'call', 'Risk review of role grants.', NOW() - INTERVAL 6 DAY),
    (6, 'email', 'Follow-up on pricing.', NOW() - INTERVAL 5 DAY),
    (7, 'meeting', 'Design audit kickoff.', NOW() - INTERVAL 4 DAY),
    (9, 'call', 'Discussed migration timeline.', NOW() - INTERVAL 3 DAY),
    (10, 'email', 'Sent the analytics proposal.', NOW() - INTERVAL 2 DAY),
    (11, 'meeting', 'Retainer renewal.', NOW() - INTERVAL 1 DAY),
    (4, 'email', 'Introduced the procurement team.', NOW() - INTERVAL 20 HOUR),
    (8, 'call', 'Checked the production schedule.', NOW() - INTERVAL 6 HOUR),
    (12, 'note', 'Waiting for the dashboard mockups.', NOW() - INTERVAL 2 HOUR);

CREATE USER 'demo_ro'@'%' IDENTIFIED BY 'demo_ro';
GRANT SELECT ON crm.* TO 'demo_ro'@'%';
FLUSH PRIVILEGES;
