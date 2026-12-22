-- The cards of the books (P179 В, migration 59).

-- GetLibrary is the finished files of a person, the newest first, each with its card; the fields of
-- the card are '' for a file that has none yet (the job makes it in the next minutes).
-- name: GetLibrary :many
SELECT f.id, f.file_name, f.category,
       COALESCE(c.title, '')::text AS title, COALESCE(c.title_bg, '')::text AS title_bg,
       COALESCE(c.author, '')::text AS author, COALESCE(c.author_bg, '')::text AS author_bg,
       COALESCE(c.language, '')::text AS language
FROM ingested_files f
LEFT JOIN book_cards c ON c.file_id = f.id
WHERE f.user_id = $1 AND f.deleted_at IS NULL AND f.status = 'completed'
ORDER BY f.created_at DESC;

-- GetFilesWithoutCard are the next finished files with no card, the newest first, with the text of
-- their first passages and the share of their passages that are written in Cyrillic: the first page
-- of a scan may be noise, and an English book has its Bulgarian name on the file.
-- name: GetFilesWithoutCard :many
SELECT f.id, f.user_id, f.file_name,
       COALESCE((SELECT string_agg(t.text, E'\n' ORDER BY t.chunk_index)
                 FROM (SELECT c.text, c.chunk_index FROM document_chunks c
                       WHERE c.file_id = f.id AND c.chunk_type = 'raw_text'
                       ORDER BY c.chunk_index LIMIT 8) t), '')::text AS first_pages,
       COALESCE((SELECT avg(CASE WHEN c.text ~ '[А-Яа-я]{3}' THEN 1 ELSE 0 END)
                 FROM document_chunks c
                 WHERE c.file_id = f.id AND c.chunk_type = 'raw_text'), 0)::float8 AS cyrillic
FROM ingested_files f
WHERE f.deleted_at IS NULL AND f.status = 'completed'
  AND NOT EXISTS (SELECT 1 FROM book_cards b WHERE b.file_id = f.id)
ORDER BY f.created_at DESC
LIMIT $1;

-- SaveBookCard keeps the card of a file that is still in the library; a card that is there stays.
-- name: SaveBookCard :execrows
INSERT INTO book_cards (file_id, user_id, title, title_bg, author, author_bg, language, source)
SELECT f.id, f.user_id, sqlc.arg(title), sqlc.arg(title_bg), sqlc.arg(author), sqlc.arg(author_bg),
       sqlc.arg(language), sqlc.arg(source)
FROM ingested_files f
WHERE f.id = sqlc.arg(file_id) AND f.deleted_at IS NULL
ON CONFLICT (file_id) DO NOTHING;

-- DeleteFileBookCard takes the card of a file that leaves the library (Database.DeleteFile).
-- name: DeleteFileBookCard :exec
DELETE FROM book_cards WHERE file_id = $1 AND user_id = $2;
