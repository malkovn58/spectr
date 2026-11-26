CREATE INDEX matrix_templates_pattern_idx_eq ON matrix_templates (pattern);

CREATE INDEX releases_catno_key_idx ON releases (upper(regexp_replace(catno, '[^A-Za-z0-9]', '', 'g')));

CREATE INDEX releases_artist_idx ON releases (artist_id);

CREATE INDEX artists_name_lower_idx ON artists (lower(name));
