-- +goose NO TRANSACTION
-- +goose Up
-- The search of the books by words with BM25 (P200, the owner, 2026-12-26), in place of ts_rank_cd over
-- the GIN index of migration 00020. The old one wanted ALL the telling words of the question in one
-- passage and could not say that a rare word tells more than a common one. BM25 takes the passages with
-- any of them and weighs every word by how rare it is in the library.
--
-- pg_textsearch must be loaded by the server at its start (shared_preload_libraries): the database is the
-- image of docker/db/Dockerfile. A server without it stops here and nothing is changed.
CREATE EXTENSION IF NOT EXISTS pg_textsearch;

-- The extension compares whole words, and PostgreSQL has no Bulgarian stemmer: word_stems leaves the first
-- five letters of a Bulgarian word ("столица", "столицата", "столици" are all "столи"). The English words
-- are left to the stemmer of PostgreSQL, through the configuration below. The question goes through the
-- same function, so the two sides cannot differ.
--
-- Measured on the 204 questions of P181, BM25 alone, the whole answer among the first 10 / 50 passages:
-- five letters 32 / 49 % (Bulgarian books) and 73 / 81 % (English), six letters 33 / 48, cutting by the
-- length of the word 30 / 45 (71 / 80), by the usual endings 31 / 51. Five is the simplest and the fastest.
-- +goose StatementBegin
CREATE FUNCTION word_stems(t text) RETURNS text
LANGUAGE sql IMMUTABLE STRICT PARALLEL SAFE AS $$
    SELECT regexp_replace(lower(t), '([а-я]{5})[а-я]+', '\1', 'g')
$$;
-- +goose StatementEnd

CREATE TEXT SEARCH CONFIGURATION book_words (COPY = english);
ALTER TEXT SEARCH CONFIGURATION book_words ALTER MAPPING FOR word, hword, hword_part WITH simple;

-- Concept summaries are left out, as in the search by meaning: their text is not the book's.
CREATE INDEX idx_document_chunks_words
    ON document_chunks USING bm25 (word_stems(text)) WITH (text_config = 'public.book_words')
    WHERE chunk_type = 'raw_text';

-- word_query is the question for that index.
-- +goose StatementBegin
CREATE FUNCTION word_query(words text) RETURNS bm25query
LANGUAGE sql STABLE STRICT PARALLEL SAFE AS $$
    SELECT to_bm25query(word_stems(words), 'idx_document_chunks_words')
$$;
-- +goose StatementEnd

DROP INDEX CONCURRENTLY IF EXISTS idx_document_chunks_text_fts;

-- +goose Down
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_document_chunks_text_fts
    ON document_chunks USING gin (to_tsvector('simple', text));
DROP FUNCTION IF EXISTS word_query(text);
DROP INDEX IF EXISTS idx_document_chunks_words;
DROP TEXT SEARCH CONFIGURATION IF EXISTS book_words;
DROP FUNCTION IF EXISTS word_stems(text);
DROP EXTENSION IF EXISTS pg_textsearch;
