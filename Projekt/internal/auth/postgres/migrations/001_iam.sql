CREATE TABLE users (
    id            BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    login         TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE roles (
    name TEXT PRIMARY KEY
);

CREATE TABLE permissions (
    name TEXT PRIMARY KEY
);

CREATE TABLE role_permissions (
    role_name       TEXT NOT NULL CONSTRAINT role_permissions_role_fk
                        REFERENCES roles (name) ON DELETE CASCADE,
    permission_name TEXT NOT NULL CONSTRAINT role_permissions_permission_fk
                        REFERENCES permissions (name) ON DELETE CASCADE,
    PRIMARY KEY (role_name, permission_name)
);

CREATE TABLE user_roles (
    user_id   BIGINT NOT NULL CONSTRAINT user_roles_user_fk
                  REFERENCES users (id) ON DELETE CASCADE,
    role_name TEXT NOT NULL CONSTRAINT user_roles_role_fk
                  REFERENCES roles (name) ON DELETE CASCADE,
    PRIMARY KEY (user_id, role_name)
);

CREATE INDEX role_permissions_permission_idx ON role_permissions (permission_name);
CREATE INDEX user_roles_role_idx ON user_roles (role_name);
