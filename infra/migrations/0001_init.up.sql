CREATE EXTENSION IF NOT EXISTS pg_trgm;

CREATE TABLE users (
    id          bigserial PRIMARY KEY,
    email       text NOT NULL UNIQUE,
    role        text NOT NULL DEFAULT 'user' CHECK (role IN ('user', 'moderator', 'admin')),
    created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE artists (
    id    bigserial PRIMARY KEY,
    name  text NOT NULL
);
CREATE INDEX artists_name_idx ON artists (name);

CREATE TABLE labels (
    id    bigserial PRIMARY KEY,
    name  text NOT NULL
);
CREATE INDEX labels_name_idx ON labels (name);

CREATE TABLE plants (
    id       bigserial PRIMARY KEY,
    name     text NOT NULL,
    country  text NOT NULL,
    periods  jsonb NOT NULL DEFAULT '[]'
);
CREATE INDEX plants_name_idx ON plants (name);
CREATE INDEX plants_country_idx ON plants (country);

CREATE TABLE releases (
    id              bigserial PRIMARY KEY,
    discogs_id      bigint NOT NULL UNIQUE,
    master_id       bigint,
    title           text NOT NULL,
    artist_id       bigint REFERENCES artists (id),
    label_id        bigint REFERENCES labels (id),
    catno           text,
    country_market  text,
    year            integer,
    kind            text,
    search_vector   tsvector GENERATED ALWAYS AS (to_tsvector('simple', coalesce(title, ''))) STORED
);
CREATE INDEX releases_catno_idx ON releases (catno);
CREATE INDEX releases_search_idx ON releases USING gin (search_vector);

CREATE TABLE barcodes (
    release_id      bigint NOT NULL REFERENCES releases (id) ON DELETE CASCADE,
    barcode         text NOT NULL,
    valid_checksum  boolean NOT NULL,
    UNIQUE (release_id, barcode)
);
CREATE INDEX barcodes_barcode_idx ON barcodes (barcode);

CREATE TABLE pressings (
    id          bigserial PRIMARY KEY,
    release_id  bigint NOT NULL REFERENCES releases (id) ON DELETE CASCADE,
    plant_id    bigint REFERENCES plants (id),
    sid_master  text,
    sid_mould   text,
    year_from   integer,
    year_to     integer,
    CHECK (year_to IS NULL OR year_from IS NULL OR year_to >= year_from)
);
CREATE INDEX pressings_release_idx ON pressings (release_id);
CREATE INDEX pressings_sid_master_idx ON pressings (sid_master);
CREATE INDEX pressings_sid_mould_idx ON pressings (sid_mould);

CREATE TABLE matrix_templates (
    id          bigserial PRIMARY KEY,
    pressing_id bigint NOT NULL REFERENCES pressings (id) ON DELETE CASCADE,
    raw         text NOT NULL,
    normalized  text NOT NULL,
    pattern     text,
    variant     text
);
CREATE INDEX matrix_templates_normalized_idx ON matrix_templates (normalized);
CREATE INDEX matrix_templates_pressing_idx ON matrix_templates (pressing_id);
CREATE INDEX matrix_templates_pattern_idx ON matrix_templates USING gin (pattern gin_trgm_ops);

CREATE TABLE sid_codes (
    id          bigserial PRIMARY KEY,
    code        text NOT NULL,
    type        text NOT NULL CHECK (type IN ('mastering', 'mould')),
    plant_id    bigint REFERENCES plants (id),
    valid_from  date,
    valid_to    date,
    trust       smallint NOT NULL DEFAULT 50 CHECK (trust BETWEEN 0 AND 100),
    status      text NOT NULL DEFAULT 'candidate' CHECK (status IN ('candidate', 'approved', 'blacklisted', 'archived')),
    CHECK (valid_to IS NULL OR valid_from IS NULL OR valid_to >= valid_from),
    UNIQUE NULLS NOT DISTINCT (code, type, plant_id, valid_from)
);
CREATE INDEX sid_codes_code_type_idx ON sid_codes (code, type);
CREATE INDEX sid_codes_status_idx ON sid_codes (status);

CREATE TABLE barcode_clones (
    barcode         text PRIMARY KEY,
    status          text NOT NULL DEFAULT 'candidate' CHECK (status IN ('candidate', 'confirmed', 'rejected')),
    evidence_count  integer NOT NULL DEFAULT 0
);
CREATE INDEX barcode_clones_status_idx ON barcode_clones (status);

CREATE TABLE tracks (
    release_id  bigint NOT NULL REFERENCES releases (id) ON DELETE CASCADE,
    position    text NOT NULL,
    title       text NOT NULL,
    duration    integer,
    PRIMARY KEY (release_id, position)
);

CREATE TABLE price_observations (
    id          bigserial PRIMARY KEY,
    release_id  bigint REFERENCES releases (id),
    pressing_id bigint REFERENCES pressings (id),
    kind        text NOT NULL,
    condition   text NOT NULL CHECK (condition IN ('poor', 'good', 'excellent')),
    price       numeric(12, 2) NOT NULL CHECK (price > 0),
    currency    char(3) NOT NULL,
    sold_at     timestamptz NOT NULL,
    city        text,
    source      text NOT NULL,
    dedup_key   text NOT NULL UNIQUE
);
CREATE INDEX price_observations_pressing_cond_sold_idx ON price_observations (pressing_id, condition, sold_at);

CREATE TABLE scan_sessions (
    id             uuid PRIMARY KEY,
    user_id        bigint REFERENCES users (id),
    keys           jsonb NOT NULL DEFAULT '{}',
    verdict        text,
    confidence     smallint,
    evidence       jsonb,
    rules_version  text,
    created_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX scan_sessions_user_created_idx ON scan_sessions (user_id, created_at);
CREATE INDEX scan_sessions_verdict_idx ON scan_sessions (verdict);

CREATE TABLE scan_frames (
    id           uuid PRIMARY KEY,
    session_id   uuid NOT NULL REFERENCES scan_sessions (id) ON DELETE CASCADE,
    kind         text NOT NULL CHECK (kind IN ('front', 'back', 'matrix', 'hub')),
    storage_key  text,
    metrics      jsonb,
    skipped      boolean NOT NULL DEFAULT false
);
CREATE INDEX scan_frames_session_idx ON scan_frames (session_id);

CREATE TABLE recognition_results (
    id               uuid PRIMARY KEY,
    frame_id         uuid NOT NULL REFERENCES scan_frames (id) ON DELETE CASCADE,
    text_raw         text NOT NULL,
    text_normalized  text NOT NULL,
    confidence       real NOT NULL,
    model_version    text NOT NULL,
    corrected_text   text
);
CREATE INDEX recognition_results_frame_idx ON recognition_results (frame_id);

CREATE TABLE library_items (
    id             uuid PRIMARY KEY,
    user_id        bigint NOT NULL REFERENCES users (id),
    pressing_id    bigint REFERENCES pressings (id),
    release_id     bigint REFERENCES releases (id),
    manual_artist  text,
    manual_album   text,
    condition      text NOT NULL CHECK (condition IN ('poor', 'good', 'excellent')),
    completeness   jsonb NOT NULL DEFAULT '{}',
    defects        jsonb NOT NULL DEFAULT '[]',
    purchase_price numeric(12, 2),
    notes          text,
    shelves        text[] NOT NULL DEFAULT '{}',
    sort_order     integer NOT NULL DEFAULT 0,
    added_at       timestamptz NOT NULL DEFAULT now(),
    deleted_at     timestamptz,
    CHECK (pressing_id IS NOT NULL OR (manual_artist IS NOT NULL AND manual_album IS NOT NULL))
);
CREATE INDEX library_items_user_deleted_idx ON library_items (user_id, deleted_at);
CREATE INDEX library_items_condition_idx ON library_items (condition);
CREATE INDEX library_items_sort_idx ON library_items (user_id, sort_order) WHERE deleted_at IS NULL;

CREATE TABLE library_history (
    id          bigserial PRIMARY KEY,
    item_id     uuid NOT NULL REFERENCES library_items (id) ON DELETE CASCADE,
    field       text NOT NULL,
    old_value   jsonb,
    new_value   jsonb,
    changed_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX library_history_item_changed_idx ON library_history (item_id, changed_at);

CREATE TABLE saved_views (
    id       bigserial PRIMARY KEY,
    user_id  bigint NOT NULL REFERENCES users (id),
    name     text NOT NULL,
    filters  jsonb NOT NULL DEFAULT '{}',
    sort     text
);
CREATE INDEX saved_views_user_idx ON saved_views (user_id);

CREATE TABLE registry_versions (
    version     text PRIMARY KEY,
    created_at  timestamptz NOT NULL DEFAULT now(),
    stats       jsonb NOT NULL DEFAULT '{}',
    checksum    text,
    status      text NOT NULL CHECK (status IN ('building', 'ready', 'published', 'rolled_back'))
);
CREATE INDEX registry_versions_status_idx ON registry_versions (status);

CREATE TABLE import_runs (
    id            bigserial PRIMARY KEY,
    dump_version  text NOT NULL,
    stage         text NOT NULL,
    status        text NOT NULL,
    stats         jsonb NOT NULL DEFAULT '{}',
    error         text,
    started_at    timestamptz NOT NULL DEFAULT now(),
    finished_at   timestamptz
);
CREATE INDEX import_runs_dump_idx ON import_runs (dump_version);
CREATE INDEX import_runs_status_idx ON import_runs (status);

CREATE TABLE moderation_queue (
    id           bigserial PRIMARY KEY,
    entity_type  text NOT NULL,
    payload      jsonb NOT NULL,
    evidence     jsonb NOT NULL DEFAULT '[]',
    trust        smallint NOT NULL DEFAULT 50,
    status       text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'rejected', 'merged', 'archived'))
);
CREATE INDEX moderation_queue_status_type_idx ON moderation_queue (status, entity_type);

CREATE TABLE audit_log (
    id          bigserial PRIMARY KEY,
    actor_id    bigint REFERENCES users (id),
    action      text NOT NULL,
    entity      text NOT NULL,
    before      jsonb,
    after       jsonb,
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX audit_log_entity_idx ON audit_log (entity);
CREATE INDEX audit_log_created_idx ON audit_log (created_at);

CREATE TABLE consents (
    user_id     bigint NOT NULL REFERENCES users (id),
    purpose     text NOT NULL,
    granted     boolean NOT NULL,
    granted_at  timestamptz,
    revoked_at  timestamptz,
    PRIMARY KEY (user_id, purpose)
);
