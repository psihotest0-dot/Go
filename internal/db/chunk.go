package db

// DocumentChunk is a chunk of a document as GetDocumentChunksByFile reads it: every column
// but the vector, which no reader of a whole document needs (P89). A search that needs the
// vector reads it in its own query.
type DocumentChunk = GetDocumentChunksByFileRow
