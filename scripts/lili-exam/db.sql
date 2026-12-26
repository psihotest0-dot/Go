-- The frozen copy of the database the exam runs on (exam.py refresh). Two things are added to it:
--
--   exam.now()    the clock of the message being asked. The search path puts it before the built-in
--                 now(), so every query of the server lives in the hour of that message.
--   exam.reset()  puts the small tables back as they were frozen, before each conversation.
--
-- It is applied to the database of the exam only (exam.py checks the name first).

CREATE SCHEMA IF NOT EXISTS exam;
CREATE TABLE IF NOT EXISTS exam.clock (
    at timestamptz NOT NULL,
    set_at timestamptz NOT NULL
);
DELETE FROM exam.clock;
INSERT INTO exam.clock VALUES (pg_catalog.now(), pg_catalog.now());

-- STABLE as the built-in one, so that an index can still be used; it goes on from the moment set.
CREATE OR REPLACE FUNCTION exam.now() RETURNS timestamptz LANGUAGE sql STABLE AS
$$ SELECT at + (pg_catalog.clock_timestamp() - set_at) FROM exam.clock $$;

ALTER DATABASE lili_exam SET search_path = exam, public, pg_catalog;

DO $$
DECLARE
    c record;
BEGIN
    -- A default holds the function it was made with, not its name.
    FOR c IN
        SELECT table_name, column_name FROM information_schema.columns
        WHERE table_schema = 'public' AND table_name NOT LIKE 'river%' AND table_name <> 'goose_db_version'
            AND column_default IN ('now()', 'CURRENT_TIMESTAMP')
    LOOP
        EXECUTE format('ALTER TABLE public.%I ALTER COLUMN %I SET DEFAULT exam.now()', c.table_name, c.column_name);
    END LOOP;
END $$;

-- The nightly and five-minute jobs have nothing to read: no memory and no diary line is made in the
-- middle of an exam.
ALTER TABLE public.messages ALTER COLUMN is_analyzed SET DEFAULT true;
ALTER TABLE public.messages ALTER COLUMN diary_checked SET DEFAULT true;
UPDATE public.messages SET is_analyzed = true, diary_checked = true WHERE NOT is_analyzed OR NOT diary_checked;
DELETE FROM public.river_job;

-- The tables a conversation can change. The library does not change in one, nor the cards of its books,
-- and it is 95 % of the size.
CREATE OR REPLACE FUNCTION exam.small_tables() RETURNS SETOF text LANGUAGE sql AS $$
    SELECT tablename::text FROM pg_tables
    WHERE schemaname = 'public' AND tablename NOT LIKE 'river%' AND tablename NOT IN
        ('document_chunks', 'book_map_lines', 'embedding_cache', 'goose_db_version', 'oracle_evaluations', 'ingested_files', 'book_cards',
         'book_map_moments')
$$;

DROP SCHEMA IF EXISTS exam_base CASCADE;
CREATE SCHEMA exam_base;
DO $$
DECLARE
    t text;
BEGIN
    FOR t IN SELECT * FROM exam.small_tables() LOOP
        EXECUTE format('CREATE TABLE exam_base.%I AS TABLE public.%I', t, t);
    END LOOP;
END $$;

CREATE OR REPLACE FUNCTION exam.reset() RETURNS void LANGUAGE plpgsql AS $$
DECLARE
    t text;
    cols text;
BEGIN
    -- No foreign keys and no triggers while the rows change places.
    PERFORM set_config('session_replication_role', 'replica', true);
    FOR t IN SELECT * FROM exam.small_tables() LOOP
        EXECUTE format('DELETE FROM public.%I', t);
        -- The columns both have: a migration newer than the copy may have added one, or the table.
        SELECT string_agg(format('%I', p.column_name), ', ') INTO cols
        FROM information_schema.columns p
        JOIN information_schema.columns b ON b.table_schema = 'exam_base' AND b.table_name = t AND b.column_name = p.column_name
        WHERE p.table_schema = 'public' AND p.table_name = t AND p.is_generated = 'NEVER';
        IF cols IS NOT NULL THEN
            EXECUTE format('INSERT INTO public.%I (%s) SELECT %s FROM exam_base.%I', t, cols, cols, t);
        END IF;
    END LOOP;
END $$;
