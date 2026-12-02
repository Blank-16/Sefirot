package database

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"
)

type Revision struct {
	ID          int64  `json:"id"`
	Path        string `json:"path"`
	CreatedAt   string `json:"createdAt"`
	ContentHash string `json:"contentHash"`
}

func (d *Database) Revisions(ctx context.Context, notePath string) ([]Revision, error) {
	rows, err := d.Reader.QueryContext(ctx, `SELECT id,path,created_at,content_hash FROM revisions WHERE path=? ORDER BY id DESC LIMIT 50`, notePath)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Revision{}
	for rows.Next() {
		var r Revision
		if err := rows.Scan(&r.ID, &r.Path, &r.CreatedAt, &r.ContentHash); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (d *Database) RevisionContent(ctx context.Context, id int64, notePath string) (string, error) {
	var colType string
	var raw []byte
	err := d.Reader.QueryRowContext(ctx, `SELECT typeof(content_html), content_html FROM revisions WHERE id=? AND path=?`, id, notePath).Scan(&colType, &raw)
	if err != nil {
		return "", err
	}
	return decompressRevisionHTML(colType, raw)
}

type EmbeddingDocument struct {
	Path        string `json:"path"`
	Title       string `json:"title"`
	Summary     string `json:"summary"`
	PlainText   string `json:"plainText"`
	ContentHash string `json:"contentHash"`
}

type StoredEmbedding struct {
	Path    string    `json:"path"`
	Title   string    `json:"title"`
	Summary string    `json:"summary"`
	Vector  []float64 `json:"vector"`
}

type Float32Embedding struct {
	Path    string    `json:"path"`
	Title   string    `json:"title"`
	Summary string    `json:"summary"`
	Vector  []float32 `json:"vector"`
}

type EmbeddingRecord struct {
	Path        string
	Model       string
	ContentHash string
	Vector      []float32
}

func encodeFloat32Blob(vec []float32) []byte {
	buf := make([]byte, len(vec)*4)
	for i, v := range vec {
		binary.LittleEndian.PutUint32(buf[i*4:], math.Float32bits(v))
	}
	return buf
}

func decodeFloat32Blob(blob []byte) ([]float32, bool) {
	if len(blob) == 0 || len(blob)%4 != 0 {
		return nil, false
	}
	out := make([]float32, len(blob)/4)
	for i := range out {
		out[i] = math.Float32frombits(binary.LittleEndian.Uint32(blob[i*4:]))
	}
	return out, true
}

func (d *Database) PendingEmbeddings(ctx context.Context, model string, limit int) ([]EmbeddingDocument, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if limit < 1 || limit > 100 {
		limit = 10
	}
	rows, err := d.Reader.QueryContext(ctx, `SELECT n.path,n.title,n.summary,substr(n.plain_text,1,12000),n.content_hash FROM notes n LEFT JOIN embeddings e ON e.path=n.path AND e.model=? WHERE e.path IS NULL OR e.content_hash<>n.content_hash ORDER BY n.updated_at DESC LIMIT ?`, model, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []EmbeddingDocument{}
	for rows.Next() {
		var v EmbeddingDocument
		if err := rows.Scan(&v.Path, &v.Title, &v.Summary, &v.PlainText, &v.ContentHash); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (d *Database) StoreEmbedding(ctx context.Context, path, model, hash string, vector []float64) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if len(vector) == 0 {
		return errors.New("embedding vector is required")
	}
	f32 := make([]float32, len(vector))
	for i, v := range vector {
		f32[i] = float32(v)
	}
	_, err := d.Writer.ExecContext(ctx, `INSERT INTO embeddings(path,model,content_hash,vector_json,vector_blob,updated_at) VALUES(?,?,?,'',?,?)
		ON CONFLICT(path,model) DO UPDATE SET content_hash=excluded.content_hash,vector_json='',vector_blob=excluded.vector_blob,updated_at=excluded.updated_at`,
		path, model, hash, encodeFloat32Blob(f32), formatTimestamp(time.Now().UTC()))
	return err
}

func (d *Database) StoreEmbeddingBatch(ctx context.Context, records []EmbeddingRecord) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if len(records) == 0 {
		return nil
	}
	for _, rec := range records {
		if len(rec.Vector) == 0 {
			return fmt.Errorf("embedding vector is required for %s (%s)", rec.Path, rec.Model)
		}
	}
	tx, err := d.Writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	now := formatTimestamp(time.Now().UTC())
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO embeddings(path,model,content_hash,vector_json,vector_blob,updated_at) VALUES(?,?,?,'',?,?)
		ON CONFLICT(path,model) DO UPDATE SET content_hash=excluded.content_hash,vector_json='',vector_blob=excluded.vector_blob,updated_at=excluded.updated_at`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, rec := range records {
		if _, err := stmt.ExecContext(ctx, rec.Path, rec.Model, rec.ContentHash, encodeFloat32Blob(rec.Vector), now); err != nil {
			return fmt.Errorf("store embedding %s (%s): %w", rec.Path, rec.Model, err)
		}
	}
	return tx.Commit()
}

func (d *Database) LoadEmbeddings(ctx context.Context, model string) ([]StoredEmbedding, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	rows, err := d.Reader.QueryContext(ctx, `SELECT n.path,n.title,n.summary,e.vector_blob,e.vector_json FROM embeddings e JOIN notes n ON n.path=e.path WHERE e.model=? AND e.content_hash=n.content_hash`, model)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []StoredEmbedding{}
	for rows.Next() {
		var v StoredEmbedding
		var blob []byte
		var rawJSON string
		if err := rows.Scan(&v.Path, &v.Title, &v.Summary, &blob, &rawJSON); err != nil {
			return nil, err
		}
		if len(blob) > 0 {
			f32, ok := decodeFloat32Blob(blob)
			if !ok {
				return nil, fmt.Errorf("corrupt embedding blob for %s: invalid length %d", v.Path, len(blob))
			}
			v.Vector = make([]float64, len(f32))
			for i, f := range f32 {
				v.Vector[i] = float64(f)
			}
			out = append(out, v)
			continue
		}
		if rawJSON == "" {
			return nil, fmt.Errorf("corrupt embedding for %s: empty vector data", v.Path)
		}
		if err := json.Unmarshal([]byte(rawJSON), &v.Vector); err != nil {
			return nil, fmt.Errorf("decode embedding vector for %s: %w", v.Path, err)
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (d *Database) LoadFloat32Embeddings(ctx context.Context, model string) ([]Float32Embedding, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	rows, err := d.Reader.QueryContext(ctx, `SELECT n.path,n.title,n.summary,e.vector_blob,e.vector_json FROM embeddings e JOIN notes n ON n.path=e.path WHERE e.model=? AND e.content_hash=n.content_hash`, model)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Float32Embedding{}
	for rows.Next() {
		var v Float32Embedding
		var blob []byte
		var rawJSON string
		if err := rows.Scan(&v.Path, &v.Title, &v.Summary, &blob, &rawJSON); err != nil {
			return nil, err
		}
		if len(blob) > 0 {
			f32, ok := decodeFloat32Blob(blob)
			if !ok {
				return nil, fmt.Errorf("corrupt embedding blob for %s: invalid length %d", v.Path, len(blob))
			}
			v.Vector = f32
			out = append(out, v)
			continue
		}
		if rawJSON == "" {
			return nil, fmt.Errorf("corrupt embedding for %s: empty vector data", v.Path)
		}
		var vec64 []float64
		if err := json.Unmarshal([]byte(rawJSON), &vec64); err != nil {
			return nil, fmt.Errorf("decode embedding vector for %s: %w", v.Path, err)
		}
		v.Vector = make([]float32, len(vec64))
		for i, f := range vec64 {
			v.Vector[i] = float32(f)
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

type AgentRun struct {
	ID               int64  `json:"id"`
	Profile          string `json:"profile"`
	WorkingDirectory string `json:"workingDirectory"`
	StartedAt        string `json:"startedAt"`
	EndedAt          string `json:"endedAt,omitempty"`
	Status           string `json:"status"`
	ExitCode         int    `json:"exitCode"`
}

func (d *Database) StartAgentRun(ctx context.Context, profile, workingDirectory string) (int64, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	tx, err := d.Writer.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	result, err := tx.ExecContext(ctx, `INSERT INTO agent_runs(profile,working_directory,started_at,status) VALUES(?,?,?,?)`, profile, workingDirectory, formatTimestamp(time.Now().UTC()), "running")
	if err != nil {
		return 0, err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return 0, err
	}
	var count int64
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM agent_runs`).Scan(&count); err != nil {
		return 0, err
	}
	if count > 2000 {
		if _, err := tx.ExecContext(ctx, `DELETE FROM agent_runs WHERE id NOT IN (SELECT id FROM agent_runs ORDER BY id DESC LIMIT 2000)`); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return id, nil
}

func (d *Database) FinishAgentRun(ctx context.Context, id int64, status string, exitCode int) error {
	if ctx == nil {
		ctx = context.Background()
	}
	_, err := d.Writer.ExecContext(ctx, `UPDATE agent_runs SET ended_at=?,status=?,exit_code=? WHERE id=?`, formatTimestamp(time.Now().UTC()), status, exitCode, id)
	return err
}

func (d *Database) MarkStaleAgentRunsInterrupted(ctx context.Context) (int64, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	res, err := d.Writer.ExecContext(ctx, `UPDATE agent_runs SET status='interrupted', ended_at=? WHERE status='running'`, formatTimestamp(time.Now().UTC()))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (d *Database) AgentRuns(ctx context.Context, limit int) ([]AgentRun, error) {
	if limit < 1 || limit > 100 {
		limit = 20
	}
	rows, err := d.Reader.QueryContext(ctx, `SELECT id,profile,working_directory,started_at,ended_at,status,exit_code FROM agent_runs ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AgentRun{}
	for rows.Next() {
		var v AgentRun
		if err := rows.Scan(&v.ID, &v.Profile, &v.WorkingDirectory, &v.StartedAt, &v.EndedAt, &v.Status, &v.ExitCode); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
