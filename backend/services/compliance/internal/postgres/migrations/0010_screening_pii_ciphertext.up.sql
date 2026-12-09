-- Screening evidence is append-only, but names, dates, nationalities and
-- provider matches remain personal data. This is a pre-live cutover: refuse
-- to rewrite an existing append-only dataset and make ciphertext the only
-- representation in the schema.
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM screening_subjects LIMIT 1)
       OR EXISTS (SELECT 1 FROM screenings LIMIT 1) THEN
        RAISE EXCEPTION 'screening PII migration requires an empty pre-live database; export and review existing rows before applying 0010';
    END IF;
END;
$$;

ALTER TABLE screening_subjects
    DROP COLUMN full_name,
    DROP COLUMN birth_date,
    DROP COLUMN nationality,
    ADD COLUMN full_name_ciphertext BYTEA,
    ADD COLUMN birth_date_ciphertext BYTEA,
    ADD COLUMN nationality_ciphertext BYTEA;

ALTER TABLE screenings
    DROP COLUMN screened_names,
    DROP COLUMN matches,
    ADD COLUMN screened_names_ciphertext BYTEA,
    ADD COLUMN matches_ciphertext BYTEA;
