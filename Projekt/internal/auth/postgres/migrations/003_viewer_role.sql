-- Self-registration gives read-only access; an administrator hands out analyst, approver or ci.
-- Before, every new account was an analyst and could scan any repository, which resolves its findings.
INSERT INTO roles (name) VALUES ('viewer');

INSERT INTO role_permissions (role_name, permission_name) VALUES
    ('viewer', 'scans:read'),
    ('viewer', 'findings:read'),
    ('viewer', 'gates:read');
