-- The book a conversation is pinned to (migration 46, agent/codeanswers/pinned_book.go).

-- Pins a file of the user to the conversation, in the place of the one pinned before. Only a
-- live, completed file of the same user is pinned: no row comes back for any other id, and the
-- caller answers "not found".
-- name: PinSessionBook :one
INSERT INTO session_books (user_id, session_id, file_id)
SELECT f.user_id, sqlc.arg('session_id'), f.id
FROM ingested_files f
WHERE f.id = sqlc.arg('file_id') AND f.user_id = sqlc.arg('user_id')
  AND f.deleted_at IS NULL AND f.status = 'completed'
ON CONFLICT (user_id, session_id) DO UPDATE SET file_id = EXCLUDED.file_id, pinned_at = now()
RETURNING file_id;

-- The pinned book of a conversation, while its file is live and completed.
-- name: GetSessionBook :one
SELECT b.file_id, f.file_name, b.pinned_at
FROM session_books b
JOIN ingested_files f ON f.id = b.file_id AND f.user_id = b.user_id
WHERE b.user_id = $1 AND b.session_id = $2
  AND f.deleted_at IS NULL AND f.status = 'completed';

-- name: UnpinSessionBook :execrows
DELETE FROM session_books WHERE user_id = $1 AND session_id = $2;

-- The pins of a file that leaves the library (Database.DeleteFile).
-- name: DeleteFileSessionBooks :execrows
DELETE FROM session_books WHERE user_id = $1 AND file_id = $2;
