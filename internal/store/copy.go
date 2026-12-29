package store

import (
	"context"
	"database/sql"

	"github.com/piwi3910/video-framework/internal/domain"
)

// CopyTo writes a complete copy of the database to a new file, while the server keeps working.
func (s *Store) CopyTo(ctx context.Context, path string) error {
	_, err := s.db.ExecContext(ctx, `VACUUM INTO ?`, path)
	return err
}

// FilesIn opens a copy of the database, checks it and lists the files it names.
func FilesIn(ctx context.Context, path string) (out []domain.AssetFile, err error) {
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		return nil, err
	}
	defer db.Close()
	var ok string
	if err := db.QueryRowContext(ctx, `PRAGMA integrity_check`).Scan(&ok); err != nil || ok != "ok" {
		if err == nil {
			err = domain.Bad("The database copy is damaged: %s", ok)
		}
		return nil, err
	}
	rows, err := db.QueryContext(ctx, `SELECT id, 'other', name, mime, size, sha256, path FROM files ORDER BY path`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		f, err := scanFile(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}
