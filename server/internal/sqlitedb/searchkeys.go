package sqlitedb

// The full-text tables of the search (search_words, search_trigrams) are
// reached by a work's number in search_keys, their rowid: item_id is an
// unindexed FTS5 column, and a delete by it reads the whole index (audit V1,
// zone 13.1, migration 00058). Every writer of the search uses these.
const (
	// SearchKey gives a work its number, once (1 argument: the work's id).
	SearchKey = `INSERT OR IGNORE INTO search_keys (item_id) VALUES (?)`
	// SearchForget removes a work's entries (1 argument: the work's id).
	SearchForgetWords    = `DELETE FROM search_words WHERE rowid = (SELECT rid FROM search_keys WHERE item_id = ?)`
	SearchForgetTrigrams = `DELETE FROM search_trigrams WHERE rowid = (SELECT rid FROM search_keys WHERE item_id = ?)`
	// SearchWords writes a work's words (5 arguments: id, title, original title, genres, credits).
	SearchWords = `INSERT INTO search_words (rowid, item_id, title, original_title, genres, credits)
		VALUES ((SELECT rid FROM search_keys WHERE item_id = ?1), ?1, ?2, ?3, ?4, ?5)`
	// SearchTrigrams writes a work's titles for the trigrams (2 arguments: id, titles).
	SearchTrigrams = `INSERT INTO search_trigrams (rowid, item_id, titles)
		VALUES ((SELECT rid FROM search_keys WHERE item_id = ?1), ?1, ?2)`
	// SearchForgetLibrary removes the entries and numbers of a library's works (1 argument: the library's id).
	SearchForgetLibraryWords = `DELETE FROM search_words WHERE rowid IN
		(SELECT k.rid FROM search_keys k JOIN media_items i ON i.id = k.item_id WHERE i.library_id = ?)`
	SearchForgetLibraryTrigrams = `DELETE FROM search_trigrams WHERE rowid IN
		(SELECT k.rid FROM search_keys k JOIN media_items i ON i.id = k.item_id WHERE i.library_id = ?)`
	SearchForgetLibraryKeys = `DELETE FROM search_keys WHERE item_id IN (SELECT id FROM media_items WHERE library_id = ?)`
)
