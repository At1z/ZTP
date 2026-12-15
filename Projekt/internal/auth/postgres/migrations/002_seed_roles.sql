-- Built-in roles and permissions. Runs once; later changes go through the admin API.
INSERT INTO roles (name) VALUES ('admin'), ('analyst'), ('approver'), ('ci');

INSERT INTO permissions (name) VALUES
    ('iam:manage'),
    ('scans:create'),
    ('scans:read'),
    ('findings:read'),
    ('findings:triage'),
    ('findings:accept-critical'),
    ('gates:read');

INSERT INTO role_permissions (role_name, permission_name) VALUES
    ('admin',    'iam:manage'),

    ('analyst',  'scans:create'),
    ('analyst',  'scans:read'),
    ('analyst',  'findings:read'),
    ('analyst',  'findings:triage'),
    ('analyst',  'gates:read'),

    ('approver', 'scans:read'),
    ('approver', 'findings:read'),
    ('approver', 'findings:triage'),
    ('approver', 'findings:accept-critical'),
    ('approver', 'gates:read'),

    ('ci',       'scans:create'),
    ('ci',       'scans:read'),
    ('ci',       'gates:read');
