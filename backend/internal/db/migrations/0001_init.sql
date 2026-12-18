-- Orbit initial schema.
--
-- Two kinds of activity are stored separately on purpose:
--   events              = application activity (something happened inside an integrated app)
--   integration_events  = integration activity (something happened to the connection / delivery
--                         between an app and Orbit: rejected payloads, auth failures, rotations…)

CREATE TABLE workspaces (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name        text NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE users (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id   uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    email          text NOT NULL,
    name           text NOT NULL,
    password_hash  text NOT NULL,
    created_at     timestamptz NOT NULL DEFAULT now(),
    last_login_at  timestamptz
);
CREATE UNIQUE INDEX users_email_key ON users (lower(email));

CREATE TABLE sessions (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id     uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash  bytea NOT NULL UNIQUE,
    created_at  timestamptz NOT NULL DEFAULT now(),
    expires_at  timestamptz NOT NULL,
    user_agent  text NOT NULL DEFAULT '',
    ip          text NOT NULL DEFAULT ''
);
CREATE INDEX sessions_user_idx ON sessions (user_id);

CREATE TABLE applications (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id      uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    slug              text NOT NULL,
    name              text NOT NULL,
    description       text NOT NULL DEFAULT '',
    icon_url          text NOT NULL DEFAULT '',
    color             text NOT NULL DEFAULT '',
    integration_type  text NOT NULL CHECK (integration_type IN ('rest', 'webhook', 'sdk')),
    status            text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'disconnected')),
    is_demo           boolean NOT NULL DEFAULT false,
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    connected_at      timestamptz,
    disconnected_at   timestamptz,
    last_event_at     timestamptz,   -- last authenticated delivery attempt (accepted or not)
    last_accepted_at  timestamptz,   -- last event that was stored
    total_events      bigint NOT NULL DEFAULT 0,
    rejected_events   bigint NOT NULL DEFAULT 0,
    UNIQUE (workspace_id, slug)
);

CREATE TABLE api_credentials (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    application_id  uuid NOT NULL REFERENCES applications(id) ON DELETE CASCADE,
    key_id          text NOT NULL UNIQUE,      -- public part of the key, used for lookup
    secret_hash     bytea NOT NULL,            -- sha256 of the full key; the key itself is never stored
    secret_hint     text NOT NULL,             -- last 4 characters, for display only
    created_by      uuid REFERENCES users(id) ON DELETE SET NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    last_used_at    timestamptz,
    revoked_at      timestamptz
);
CREATE INDEX api_credentials_app_idx ON api_credentials (application_id);

CREATE TABLE events (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id    uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    application_id  uuid NOT NULL REFERENCES applications(id) ON DELETE CASCADE,
    event_id        text NOT NULL,             -- id supplied by the source (or derived), used for dedup
    source          text NOT NULL,
    event_type      text NOT NULL,
    category        text NOT NULL,
    schema_version  text NOT NULL,
    occurred_at     timestamptz NOT NULL,
    received_at     timestamptz NOT NULL DEFAULT now(),
    subject_type    text,
    subject_id      text,
    subject_name    text,
    outcome_status  text,                      -- as sent by the application, lower-cased
    outcome_class   text CHECK (outcome_class IN ('success', 'failure', 'neutral')),
    summary         text,
    metadata        jsonb NOT NULL DEFAULT '{}'::jsonb,
    payload         jsonb NOT NULL DEFAULT '{}'::jsonb,
    links           jsonb NOT NULL DEFAULT '[]'::jsonb,
    envelope        json NOT NULL,             -- the original envelope, byte for byte (json, not jsonb, keeps key order and formatting)
    is_demo         boolean NOT NULL DEFAULT false,
    search          tsvector GENERATED ALWAYS AS (
        to_tsvector('simple',
            coalesce(event_type, '') || ' ' ||
            translate(coalesce(event_type, ''), '._-', '   ') || ' ' ||
            coalesce(summary, '') || ' ' ||
            coalesce(subject_type, '') || ' ' ||
            coalesce(subject_id, '') || ' ' ||
            coalesce(subject_name, '') || ' ' ||
            event_id)
    ) STORED,
    UNIQUE (application_id, event_id)
);
CREATE INDEX events_ws_occurred_idx  ON events (workspace_id, occurred_at DESC, id DESC);
CREATE INDEX events_ws_received_idx  ON events (workspace_id, received_at DESC);
CREATE INDEX events_app_occurred_idx ON events (application_id, occurred_at DESC);
CREATE INDEX events_ws_type_idx      ON events (workspace_id, event_type);
CREATE INDEX events_ws_category_idx  ON events (workspace_id, category);
CREATE INDEX events_ws_outcome_idx   ON events (workspace_id, outcome_class);
CREATE INDEX events_search_idx       ON events USING gin (search);

CREATE TABLE integration_events (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id    uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    application_id  uuid REFERENCES applications(id) ON DELETE CASCADE,
    type            text NOT NULL,
    severity        text NOT NULL CHECK (severity IN ('info', 'warning', 'error')),
    message         text NOT NULL,
    details         jsonb NOT NULL DEFAULT '{}'::jsonb,
    occurred_at     timestamptz NOT NULL DEFAULT now(),
    is_demo         boolean NOT NULL DEFAULT false
);
CREATE INDEX integration_events_app_idx ON integration_events (application_id, occurred_at DESC);
CREATE INDEX integration_events_ws_idx  ON integration_events (workspace_id, occurred_at DESC);

CREATE TABLE reports (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id    uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    application_id  uuid NOT NULL REFERENCES applications(id) ON DELETE CASCADE,
    event_ref       uuid REFERENCES events(id) ON DELETE SET NULL,
    title           text NOT NULL,
    category        text NOT NULL,
    description     text NOT NULL DEFAULT '',
    url             text NOT NULL,
    created_at      timestamptz NOT NULL,
    is_demo         boolean NOT NULL DEFAULT false,
    UNIQUE (application_id, url)
);
CREATE INDEX reports_ws_created_idx ON reports (workspace_id, created_at DESC);

CREATE TABLE audit_logs (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id   uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    actor_user_id  uuid REFERENCES users(id) ON DELETE SET NULL,
    actor_email    text NOT NULL DEFAULT '',
    action         text NOT NULL,
    target_type    text NOT NULL,
    target_id      text NOT NULL DEFAULT '',
    target_name    text NOT NULL DEFAULT '',
    details        jsonb NOT NULL DEFAULT '{}'::jsonb,
    ip             text NOT NULL DEFAULT '',
    created_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX audit_logs_ws_idx ON audit_logs (workspace_id, created_at DESC);
