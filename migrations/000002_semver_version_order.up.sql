CREATE FUNCTION specstore_semver_key(version_text TEXT) RETURNS TEXT
LANGUAGE plpgsql IMMUTABLE STRICT PARALLEL SAFE AS $$
DECLARE
    parts TEXT[];
    identifier TEXT;
    sort_key TEXT := '';
BEGIN
    parts := regexp_match(version_text COLLATE "C",
        '^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-([0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*))?(?:\+[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?$');
    IF parts IS NULL THEN
        RETURN '';
    END IF;

    -- Prefix decimal digits with their length to compare unbounded integers as text.
    FOREACH identifier IN ARRAY parts[1:3] LOOP
        sort_key := sort_key || lpad(length(identifier)::text, 10, '0') || identifier;
    END LOOP;
    IF parts[4] IS NULL THEN
        RETURN sort_key || '2';
    END IF;

    sort_key := sort_key || '1';
    FOREACH identifier IN ARRAY string_to_array(parts[4], '.') LOOP
        IF identifier COLLATE "C" ~ '^[0-9]+$' THEN
            IF length(identifier) > 1 AND left(identifier, 1) = '0' THEN
                RETURN '';
            END IF;
            sort_key := sort_key || '1' || lpad(length(identifier)::text, 10, '0') || identifier;
        ELSE
            sort_key := sort_key || '2' || identifier;
        END IF;
        -- '!' sorts before every permitted identifier character in the C collation.
        sort_key := sort_key || '!';
    END LOOP;
    RETURN sort_key;
END;
$$;

CREATE INDEX idx_spec_versions_semver ON spec_versions (
    service_id,
    specstore_semver_key(version) COLLATE "C" DESC,
    version COLLATE "C" DESC
);
