-- The transactional outbox (backend/libs/outbox Schema). Copied, not
-- generated: a merged migration never changes, even if the library's
-- schema later does.
CREATE TABLE outbox (
    id             uuid        PRIMARY KEY,
    aggregate_type text        NOT NULL,
    aggregate_id   text        NOT NULL,
    event_type     text        NOT NULL,
    payload        bytea       NOT NULL,
    headers        jsonb       NOT NULL DEFAULT '{}'::jsonb,
    created_at     timestamptz NOT NULL DEFAULT clock_timestamp(),
    published_at   timestamptz
);

CREATE INDEX outbox_unpublished ON outbox (created_at, id) WHERE published_at IS NULL;

CREATE FUNCTION outbox_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        RAISE EXCEPTION 'outbox rows are never deleted';
    END IF;
    IF OLD.published_at IS NOT NULL
       OR NEW.published_at IS NULL
       OR (NEW.id, NEW.aggregate_type, NEW.aggregate_id, NEW.event_type, NEW.payload, NEW.headers, NEW.created_at)
          IS DISTINCT FROM
          (OLD.id, OLD.aggregate_type, OLD.aggregate_id, OLD.event_type, OLD.payload, OLD.headers, OLD.created_at) THEN
        RAISE EXCEPTION 'outbox rows are append-only; only published_at may be set, once';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER outbox_guard BEFORE UPDATE OR DELETE ON outbox
    FOR EACH ROW EXECUTE FUNCTION outbox_guard();
