package ledger

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/filesystem"
	"github.com/compdani/lineledger/internal/quickbooks/backup"
)

// The full transaction history does not fit the job record next to the
// inspection report, so it is staged as a private gzip file in the uploads
// collection under the backup step. Files under that step are not listed or
// downloadable, and the file goes with the inspection: dismissal, a new
// upload, and the 24-hour prune all delete it.
const (
	quickBooksBackupHistoryVersion     = 1
	quickBooksBackupHistoryFilename    = "transaction-history.json.gz"
	quickBooksBackupHistoryMaxBytes    = 16 << 20
	quickBooksBackupHistoryMaxExpanded = 256 << 20
)

// quickBooksBackupHistorySummary is the part of the staged history that the
// Setup report shows.
type quickBooksBackupHistorySummary struct {
	Transactions int `json:"transactions"`
	Lines        int `json:"lines"`
	Unreadable   int `json:"unreadable"`
}

// quickBooksBackupHistoryRef binds the job to its staged file.
type quickBooksBackupHistoryRef struct {
	UploadID string `json:"upload_id"`
	SHA256   string `json:"sha256"`
	Size     int64  `json:"size_bytes"`
}

type quickBooksBackupHistory struct {
	Version      int                                `json:"version"`
	SourceSHA256 string                             `json:"source_sha256"`
	Decoder      string                             `json:"decoder"`
	Transactions []backup.MAUITransaction           `json:"transactions"`
	Unreadable   []backup.MAUIUnreadableTransaction `json:"unreadable,omitempty"`
}

var errQuickBooksBackupHistoryUnavailable = fmt.Errorf("%w: the backup's transaction history is no longer staged; upload the backup again", ErrInvalidCommand)

func summarizeQuickBooksBackupHistory(history *backup.MAUITransactionHistory) quickBooksBackupHistorySummary {
	summary := quickBooksBackupHistorySummary{Transactions: len(history.Transactions), Unreadable: len(history.Unreadable)}
	for _, txn := range history.Transactions {
		summary.Lines += len(txn.Lines)
	}
	return summary
}

func encodeQuickBooksBackupHistory(history *backup.MAUITransactionHistory, sourceSHA256 string) ([]byte, error) {
	var buf bytes.Buffer
	zw, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		return nil, err
	}
	if err := json.NewEncoder(zw).Encode(quickBooksBackupHistory{
		Version: quickBooksBackupHistoryVersion, SourceSHA256: sourceSHA256, Decoder: quickBooksBackupDecoder,
		Transactions: history.Transactions, Unreadable: history.Unreadable,
	}); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// stageQuickBooksBackupHistory saves the encoded history for the job's run.
// Call it in the transaction that saves the report.
func stageQuickBooksBackupHistory(tx core.App, job *core.Record, data []byte) (*quickBooksBackupHistoryRef, error) {
	col, err := tx.FindCollectionByNameOrId(CollectionQuickBooksUploads)
	if err != nil {
		return nil, err
	}
	file, err := filesystem.NewFileFromBytes(data, quickBooksBackupHistoryFilename)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	rec := core.NewRecord(col)
	rec.Set("company", job.GetString("company"))
	rec.Set("run", job.GetString("run"))
	rec.Set("step", QuickBooksBackupStep)
	rec.Set("filename", quickBooksBackupHistoryFilename)
	rec.Set("sha256", hex.EncodeToString(sum[:]))
	rec.Set("size_bytes", len(data))
	rec.Set("file", file)
	if err := tx.Save(rec); err != nil {
		return nil, err
	}
	return &quickBooksBackupHistoryRef{UploadID: rec.Id, SHA256: hex.EncodeToString(sum[:]), Size: int64(len(data))}, nil
}

// loadQuickBooksBackupHistory reads the staged history of a completed
// inspection and checks it against the job and the source backup.
func loadQuickBooksBackupHistory(ctx context.Context, app core.App, job *core.Record) (*quickBooksBackupHistory, error) {
	var stage quickBooksBackupStage
	if err := job.UnmarshalJSONField("result", &stage); err != nil {
		return nil, err
	}
	ref := stage.HistoryFile
	if ref == nil {
		return nil, errQuickBooksBackupHistoryUnavailable
	}
	upload, err := findQuickBooksBackupUpload(app, job, ref.UploadID)
	if err != nil {
		return nil, err
	}
	if upload == nil || upload.GetString("sha256") != ref.SHA256 || int64(upload.GetInt("size_bytes")) != ref.Size ||
		ref.Size < 1 || ref.Size > quickBooksBackupHistoryMaxBytes {
		return nil, errQuickBooksBackupHistoryUnavailable
	}
	fsys, err := app.NewFilesystem()
	if err != nil {
		return nil, err
	}
	defer fsys.Close()
	fsys.SetContext(ctx)
	reader, err := fsys.GetReader(upload.BaseFilesPath() + "/" + upload.GetString("file"))
	if err != nil {
		return nil, errQuickBooksBackupHistoryUnavailable
	}
	defer reader.Close()
	data, err := io.ReadAll(io.LimitReader(reader, ref.Size+1))
	if err != nil {
		return nil, err
	}
	if sum := sha256.Sum256(data); int64(len(data)) != ref.Size || hex.EncodeToString(sum[:]) != ref.SHA256 {
		return nil, errQuickBooksBackupHistoryUnavailable
	}
	history, err := decodeQuickBooksBackupHistory(data)
	if err != nil || history.SourceSHA256 != stage.SourceSHA256 {
		return nil, errQuickBooksBackupHistoryUnavailable
	}
	return history, nil
}

func decodeQuickBooksBackupHistory(data []byte) (*quickBooksBackupHistory, error) {
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	limited := &io.LimitedReader{R: zr, N: quickBooksBackupHistoryMaxExpanded + 1}
	var history quickBooksBackupHistory
	if err := json.NewDecoder(limited).Decode(&history); err != nil {
		return nil, err
	}
	if limited.N == 0 {
		return nil, errors.New("staged history exceeds its expanded limit")
	}
	if history.Version != quickBooksBackupHistoryVersion {
		return nil, errors.New("unsupported staged history version")
	}
	return &history, nil
}

// deleteQuickBooksBackupHistory removes the staged file named in the job's
// result. A missing or unreadable result leaves nothing to remove.
func deleteQuickBooksBackupHistory(tx core.App, job *core.Record) error {
	var stage struct {
		HistoryFile *quickBooksBackupHistoryRef `json:"history_file"`
	}
	if err := job.UnmarshalJSONField("result", &stage); err != nil || stage.HistoryFile == nil {
		return nil
	}
	upload, err := findQuickBooksBackupUpload(tx, job, stage.HistoryFile.UploadID)
	if err != nil || upload == nil {
		return err
	}
	return tx.Delete(upload)
}
