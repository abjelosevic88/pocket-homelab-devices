package store

import "context"

// Firmware is one stored release: <Name>.bin and <Name>.bin.sig on disk.
type Firmware struct {
	ID         int64  `json:"id"`
	Kind       string `json:"kind"`
	Name       string `json:"name"`
	File       string `json:"file"` // Name + ".bin"
	Version    string `json:"version"`
	Project    string `json:"project"`
	Size       int64  `json:"size"`
	SHA256     string `json:"sha256"`
	SigSize    int64  `json:"sig_size"`
	UploadedBy string `json:"uploaded_by"`
	UploadedAt string `json:"uploaded_at"`
}

const firmwareCols = `id, kind, name, version, project, size, sha256, sig_size, uploaded_by, uploaded_at`

func scanFirmware(r scanner) (*Firmware, error) {
	var f Firmware
	if err := r.Scan(&f.ID, &f.Kind, &f.Name, &f.Version, &f.Project, &f.Size, &f.SHA256, &f.SigSize, &f.UploadedBy, &f.UploadedAt); err != nil {
		return nil, notFound(err)
	}
	f.File = f.Name + ".bin"
	return &f, nil
}

// ListFirmware lists the releases, newest upload first.
func (s *Store) ListFirmware(ctx context.Context) ([]Firmware, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+firmwareCols+` FROM firmware ORDER BY uploaded_at DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Firmware{}
	for rows.Next() {
		f, err := scanFirmware(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *f)
	}
	return out, rows.Err()
}

// GetFirmware returns one release.
func (s *Store) GetFirmware(ctx context.Context, id int64) (*Firmware, error) {
	return scanFirmware(s.DB.QueryRowContext(ctx, `SELECT `+firmwareCols+` FROM firmware WHERE id = ?`, id))
}

// FirmwareByName finds a release by its file name without .bin.
func (s *Store) FirmwareByName(ctx context.Context, name string) (*Firmware, error) {
	return scanFirmware(s.DB.QueryRowContext(ctx, `SELECT `+firmwareCols+` FROM firmware WHERE name = ?`, name))
}

// AddFirmware records a release whose files are already on disk; a name
// already there is a conflict.
func (s *Store) AddFirmware(ctx context.Context, f *Firmware) error {
	res, err := s.DB.ExecContext(ctx, `INSERT INTO firmware (kind, name, version, project, size, sha256, sig_size, uploaded_by) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		f.Kind, f.Name, f.Version, f.Project, f.Size, f.SHA256, f.SigSize, f.UploadedBy)
	if err != nil {
		return conflict(err)
	}
	id, _ := res.LastInsertId()
	got, err := s.GetFirmware(ctx, id)
	if err == nil {
		*f = *got
	}
	return err
}

// DeleteFirmware removes a release's row (the caller removes the files).
func (s *Store) DeleteFirmware(ctx context.Context, id int64) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM firmware WHERE id = ?`, id)
	return affected(res, err)
}

// SetCommandArgs records what was really sent (the firmware address is made
// when the command goes out, from the address the device used).
func (s *Store) SetCommandArgs(ctx context.Context, id int64, args map[string]any) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE device_commands SET args = ? WHERE id = ?`, mustJSON(args), id)
	return err
}

// OpenCommand says whether a command of this name is queued, or was sent
// after since and has no result yet.
func (s *Store) OpenCommand(ctx context.Context, deviceID int64, name, since string) bool {
	var n int
	_ = s.DB.QueryRowContext(ctx, `SELECT COUNT(1) FROM device_commands WHERE device_id = ? AND name = ? AND (state = 'queued' OR (state = 'sent' AND sent_at >= ?))`,
		deviceID, name, since).Scan(&n)
	return n > 0
}
