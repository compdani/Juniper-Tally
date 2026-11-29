package ledger

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/quickbooks"
)

const (
	CollectionJobs = access.CollectionJobs

	QuickBooksJobKindReplay = "quickbooks_full_history_replay"

	JobStatusQueued    = "queued"
	JobStatusRunning   = "running"
	JobStatusCompleted = "completed"
	JobStatusFailed    = "failed"
	JobStatusCanceled  = "canceled"

	defaultJobMaxAttempts = 3
)

var (
	// ErrJobNotFound is returned when a background job does not exist in the
	// caller's authorized company.
	ErrJobNotFound = errors.New("background job not found")

	// ErrJobFenced is returned when a migration run's fencing token advanced
	// (for example, due to full-history rollback or abandon) so a worker must
	// stop immediately without writing further ledger rows.
	ErrJobFenced = errors.New("background job fenced by newer migration state")
)

// QuickBooksReplayJobPayload identifies staged tenant uploads and replay
// options for a durable background QuickBooks General Ledger replay job.
type QuickBooksReplayJobPayload struct {
	UploadIDs            []string `json:"upload_ids"`
	AccountTypesUploadID string   `json:"account_types_upload_id,omitempty"`
	SourceFormat         string   `json:"source_format"`
	AutoCreateAccounts   bool     `json:"auto_create_accounts"`
	LinkContactNames     bool     `json:"link_contact_names"`
	ReconstructDocuments bool     `json:"reconstruct_documents"`
}

// QuickBooksJobView is the JSON projection of a durable ll_jobs record.
type QuickBooksJobView struct {
	ID            string          `json:"id"`
	RunID         string          `json:"run_id"`
	Kind          string          `json:"kind"`
	Status        string          `json:"status"`
	FencingToken  int             `json:"fencing_token"`
	ProgressTotal int             `json:"progress_total"`
	ProgressDone  int             `json:"progress_done"`
	Attempts      int             `json:"attempts"`
	MaxAttempts   int             `json:"max_attempts"`
	LastError     string          `json:"last_error,omitempty"`
	Result        json.RawMessage `json:"result,omitempty"`
	StartedAt     string          `json:"started_at,omitempty"`
	CompletedAt   string          `json:"completed_at,omitempty"`
	CanceledAt    string          `json:"canceled_at,omitempty"`
	Created       string          `json:"created"`
	Updated       string          `json:"updated"`
}

// EnqueueQuickBooksReplayJob validates that all referenced staged uploads belong
// to companyID and enqueues a fenced background replay job bound to the
// company's active full_history migration run.
func (s *Service) EnqueueQuickBooksReplayJob(
	ctx context.Context,
	actor *access.Principal,
	companyID string,
	payload QuickBooksReplayJobPayload,
) (QuickBooksJobView, error) {
	if s == nil || s.app == nil || s.authorizer == nil {
		return QuickBooksJobView{}, access.ErrInvalidActor
	}
	if len(payload.UploadIDs) == 0 {
		return QuickBooksJobView{}, fmt.Errorf("%w: at least one staged upload_id is required", ErrInvalidCommand)
	}
	format := strings.ToLower(strings.TrimSpace(payload.SourceFormat))
	if format == "" {
		format = "csv"
	}
	if format != "csv" && format != "iif" {
		return QuickBooksJobView{}, fmt.Errorf("%w: unsupported source_format %q", ErrInvalidCommand, payload.SourceFormat)
	}
	payload.SourceFormat = format

	var view QuickBooksJobView
	err := s.app.RunInTransaction(func(txApp core.App) error {
		tenant, err := s.authorizer.AuthorizeInTx(txApp, actor, companyID, wizardAuthOptions)
		if err != nil {
			return err
		}
		if strings.TrimSpace(tenant.Company.GetString("lock_date")) != "" {
			return fmt.Errorf("%w: company books are locked", ErrPeriodLocked)
		}
		run, err := requireInProgressMigrationRun(txApp, tenant.Company.Id)
		if err != nil {
			return err
		}
		if QuickBooksMigrationMode(run.GetString("mode")) != QuickBooksModeFullHistory {
			return fmt.Errorf("%w: background general-ledger replay requires full_history mode", ErrInvalidCommand)
		}

		// Verify every referenced upload belongs to this company.
		for _, id := range payload.UploadIDs {
			rec, err := txApp.FindFirstRecordByFilter(
				CollectionQuickBooksUploads,
				"id = {:id} && company = {:company}",
				dbx.Params{"id": strings.TrimSpace(id), "company": tenant.Company.Id},
			)
			if err != nil || rec == nil {
				return fmt.Errorf("%w: staged upload %q not found", ErrInvalidCommand, id)
			}
		}
		if tid := strings.TrimSpace(payload.AccountTypesUploadID); tid != "" {
			rec, err := txApp.FindFirstRecordByFilter(
				CollectionQuickBooksUploads,
				"id = {:id} && company = {:company}",
				dbx.Params{"id": tid, "company": tenant.Company.Id},
			)
			if err != nil || rec == nil {
				return fmt.Errorf("%w: staged account types upload %q not found", ErrInvalidCommand, tid)
			}
		}

		col, err := txApp.FindCollectionByNameOrId(CollectionJobs)
		if err != nil {
			return fmt.Errorf("find %s collection: %w", CollectionJobs, err)
		}
		job := core.NewRecord(col)
		job.Set("company", tenant.Company.Id)
		job.Set("run", run.Id)
		if tenant.Principal.Kind == access.ActorStaff {
			job.Set("requested_by", tenant.Principal.ActorID)
		}
		job.Set("kind", QuickBooksJobKindReplay)
		job.Set("status", JobStatusQueued)
		job.Set("fencing_token", run.GetInt("fencing_token"))
		job.Set("payload", payload)
		job.Set("progress_total", 0)
		job.Set("progress_done", 0)
		job.Set("attempts", 0)
		job.Set("max_attempts", defaultJobMaxAttempts)
		if err := txApp.Save(job); err != nil {
			return fmt.Errorf("enqueue replay job: %w", err)
		}
		view = projectQuickBooksJob(job)
		return nil
	})
	if err != nil {
		return QuickBooksJobView{}, err
	}
	return view, nil
}

// GetQuickBooksJob returns the company-scoped projection of a background job.
func (s *Service) GetQuickBooksJob(
	ctx context.Context,
	actor *access.Principal,
	companyID string,
	jobID string,
) (QuickBooksJobView, error) {
	if s == nil || s.app == nil || s.authorizer == nil {
		return QuickBooksJobView{}, access.ErrInvalidActor
	}
	var view QuickBooksJobView
	err := s.app.RunInTransaction(func(txApp core.App) error {
		tenant, err := s.authorizer.AuthorizeInTx(txApp, actor, companyID, wizardAuthOptions)
		if err != nil {
			return err
		}
		job, err := txApp.FindFirstRecordByFilter(
			CollectionJobs,
			"id = {:id} && company = {:company}",
			dbx.Params{"id": strings.TrimSpace(jobID), "company": tenant.Company.Id},
		)
		if err != nil || job == nil {
			return ErrJobNotFound
		}
		view = projectQuickBooksJob(job)
		return nil
	})
	if err != nil {
		return QuickBooksJobView{}, err
	}
	return view, nil
}

// RunQuickBooksReplayJob claims and executes one queued (or retryable failed)
// QuickBooks General Ledger replay job. Every posted transaction checks the
// migration run's fencing_token inside its write transaction so a concurrent
// rollback or abandon stops the worker immediately without leaking stale rows.
func (s *Service) RunQuickBooksReplayJob(
	ctx context.Context,
	actor *access.Principal,
	companyID string,
	jobID string,
	workerID string,
) (QuickBooksJobView, error) {
	if s == nil || s.app == nil || s.authorizer == nil {
		return QuickBooksJobView{}, access.ErrInvalidActor
	}
	if strings.TrimSpace(workerID) == "" {
		workerID = "worker-local"
	}

	var (
		companyRecID string
		runID        string
		fencingToken int
		payload      QuickBooksReplayJobPayload
		uploadRecs   []*core.Record
		typeHintRec  *core.Record
		alreadyDone  *QuickBooksJobView
	)

	// 1. Claim job transactionally and verify fencing token before loading files.
	claimErr := s.app.RunInTransaction(func(txApp core.App) error {
		tenant, err := s.authorizer.AuthorizeInTx(txApp, actor, companyID, wizardAuthOptions)
		if err != nil {
			return err
		}
		companyRecID = tenant.Company.Id

		job, err := txApp.FindFirstRecordByFilter(
			CollectionJobs,
			"id = {:id} && company = {:company}",
			dbx.Params{"id": strings.TrimSpace(jobID), "company": companyRecID},
		)
		if err != nil || job == nil {
			return ErrJobNotFound
		}
		status := job.GetString("status")
		if status == JobStatusCompleted || status == JobStatusCanceled {
			v := projectQuickBooksJob(job)
			alreadyDone = &v
			return nil
		}
		if status == JobStatusRunning {
			return fmt.Errorf("%w: job %q is already running", ErrJournalConflict, job.Id)
		}

		runID = job.GetString("run")
		fencingToken = job.GetInt("fencing_token")
		run, err := txApp.FindRecordById(CollectionDataMigrationRuns, runID)
		if err != nil || run == nil ||
			run.GetString("status") != string(QuickBooksStatusInProgress) ||
			run.GetInt("fencing_token") != fencingToken {
			nowUTC := time.Now().UTC()
			job.Set("status", JobStatusCanceled)
			job.Set("canceled_at", nowUTC)
			job.Set("last_error", ErrJobFenced.Error())
			if err := txApp.Save(job); err != nil {
				return fmt.Errorf("mark fenced job canceled: %w", err)
			}
			v := projectQuickBooksJob(job)
			alreadyDone = &v
			return nil
		}

		rawPayload := job.GetString("payload")
		if err := json.Unmarshal([]byte(rawPayload), &payload); err != nil {
			return fmt.Errorf("%w: corrupt job payload: %v", ErrInvalidCommand, err)
		}

		uploadRecs = make([]*core.Record, 0, len(payload.UploadIDs))
		for _, uid := range payload.UploadIDs {
			rec, err := txApp.FindFirstRecordByFilter(
				CollectionQuickBooksUploads,
				"id = {:id} && company = {:company}",
				dbx.Params{"id": uid, "company": companyRecID},
			)
			if err != nil || rec == nil {
				return fmt.Errorf("%w: staged upload %q missing", ErrInvalidCommand, uid)
			}
			uploadRecs = append(uploadRecs, rec)
		}
		if payload.AccountTypesUploadID != "" {
			rec, err := txApp.FindFirstRecordByFilter(
				CollectionQuickBooksUploads,
				"id = {:id} && company = {:company}",
				dbx.Params{"id": payload.AccountTypesUploadID, "company": companyRecID},
			)
			if err != nil || rec == nil {
				return fmt.Errorf("%w: staged account types upload missing", ErrInvalidCommand)
			}
			typeHintRec = rec
		}

		job.Set("status", JobStatusRunning)
		job.Set("worker_id", workerID)
		job.Set("attempts", job.GetInt("attempts")+1)
		job.Set("started_at", time.Now().UTC())
		job.Set("last_error", "")
		if err := txApp.Save(job); err != nil {
			return fmt.Errorf("claim replay job: %w", err)
		}
		return nil
	})
	if claimErr != nil {
		return QuickBooksJobView{}, claimErr
	}
	if alreadyDone != nil {
		return *alreadyDone, nil
	}

	// 2. Read staged files from PocketBase's protected filesystem.
	fsys, err := s.app.NewFilesystem()
	if err != nil {
		return s.failQuickBooksJob(companyRecID, jobID, fmt.Errorf("open filesystem: %w", err))
	}
	defer fsys.Close()

	readUploadBytes := func(rec *core.Record) ([]byte, error) {
		key := rec.BaseFilesPath() + "/" + rec.GetString("file")
		rc, err := fsys.GetReader(key)
		if err != nil {
			return nil, fmt.Errorf("open staged file %s: %w", rec.Id, err)
		}
		defer rc.Close()
		return io.ReadAll(rc)
	}

	rawFiles := make([][]byte, 0, len(uploadRecs))
	for _, rec := range uploadRecs {
		b, err := readUploadBytes(rec)
		if err != nil {
			return s.failQuickBooksJob(companyRecID, jobID, err)
		}
		rawFiles = append(rawFiles, b)
	}

	hints := quickbooks.TypeHints{
		ByCode: make(map[string]quickbooks.Subtype),
		ByName: make(map[string]quickbooks.Subtype),
	}
	if payload.AutoCreateAccounts {
		if payload.SourceFormat == "iif" {
			for _, data := range rawFiles {
				if iifTypes, err := quickbooks.ParseIIFAccountTypes(bytes.NewReader(data)); err == nil {
					for k, v := range iifTypes {
						if _, exists := hints.ByName[k]; !exists {
							hints.ByName[k] = v
						}
					}
				}
			}
		} else if typeHintRec != nil {
			if b, err := readUploadBytes(typeHintRec); err == nil {
				if parsedHints, err := quickbooks.ParseTypeHints(bytes.NewReader(b)); err == nil {
					hints = parsedHints
				}
			}
		}
	}

	sources := make([]QuickBooksReplaySource, 0, len(rawFiles))
	for _, data := range rawFiles {
		buf := data
		if payload.SourceFormat == "iif" {
			sources = append(sources, func() (QuickBooksTransactionStream, error) {
				return quickbooks.NewIIFReader(bytes.NewReader(buf))
			})
		} else {
			sources = append(sources, func() (QuickBooksTransactionStream, error) {
				return quickbooks.NewJournalCSVReader(bytes.NewReader(buf))
			})
		}
	}

	// 3. Execute replay with per-transaction fencing check and periodic progress persistence.
	checkFence := func(txApp core.App) error {
		run, err := txApp.FindRecordById(CollectionDataMigrationRuns, runID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrJobFenced
			}
			return err
		}
		if run.GetString("status") != string(QuickBooksStatusInProgress) ||
			run.GetInt("fencing_token") != fencingToken {
			return ErrJobFenced
		}
		job, err := txApp.FindRecordById(CollectionJobs, jobID)
		if err != nil || job.GetString("status") != JobStatusRunning {
			return ErrJobFenced
		}
		return nil
	}

	opts := QuickBooksReplayOptions{
		AutoCreateAccounts:   payload.AutoCreateAccounts,
		LinkContactNames:     payload.LinkContactNames,
		ReconstructDocuments: payload.ReconstructDocuments,
		TypeHints:            hints,
		CheckFence:           checkFence,
		OnProgress: func(committed int) {
			_ = s.app.RunInTransaction(func(txApp core.App) error {
				job, err := txApp.FindRecordById(CollectionJobs, jobID)
				if err != nil || job == nil || job.GetString("status") != JobStatusRunning {
					return nil
				}
				job.Set("progress_done", committed)
				return txApp.Save(job)
			})
		},
	}

	replayRes, replayErr := s.CommitQuickBooksReplay(ctx, actor, companyRecID, sources, opts)
	if replayErr != nil {
		if errors.Is(replayErr, ErrJobFenced) {
			return s.cancelQuickBooksJob(companyRecID, jobID, ErrJobFenced.Error())
		}
		return s.failQuickBooksJob(companyRecID, jobID, replayErr)
	}

	if payload.ReconstructDocuments && replayRes.Summary.DocumentsCreated > 0 {
		if _, err := s.BackfillQuickBooksControlContacts(ctx, actor, companyRecID); err != nil {
			return s.failQuickBooksJob(companyRecID, jobID, err)
		}
	}

	// 4. Finalize job and record general_ledger step summary only if fence still holds.
	var finalView QuickBooksJobView
	finishErr := s.app.RunInTransaction(func(txApp core.App) error {
		if err := checkFence(txApp); err != nil {
			return err
		}
		job, err := txApp.FindRecordById(CollectionJobs, jobID)
		if err != nil {
			return err
		}
		nowUTC := time.Now().UTC()
		job.Set("status", JobStatusCompleted)
		job.Set("progress_total", replayRes.Summary.Transactions)
		job.Set("progress_done", replayRes.Summary.Committed)
		job.Set("result", replayRes)
		job.Set("completed_at", nowUTC)
		job.Set("last_error", "")
		if err := txApp.Save(job); err != nil {
			return fmt.Errorf("complete replay job: %w", err)
		}

		run, err := txApp.FindRecordById(CollectionDataMigrationRuns, runID)
		if err == nil && run != nil {
			results := decodeStepResults(run)
			results["general_ledger"] = map[string]any{
				"committed_at": nowUTC.Format(time.RFC3339),
				"job_id":       job.Id,
				"summary":      replayRes.Summary,
			}
			run.Set("step_results", results)
			run.Set("revision", run.GetInt("revision")+1)
			if err := txApp.Save(run); err != nil {
				return fmt.Errorf("record general_ledger step result: %w", err)
			}
		}

		finalView = projectQuickBooksJob(job)
		return nil
	})
	if finishErr != nil {
		if errors.Is(finishErr, ErrJobFenced) {
			return s.cancelQuickBooksJob(companyRecID, jobID, ErrJobFenced.Error())
		}
		return QuickBooksJobView{}, finishErr
	}
	return finalView, nil
}

// CancelQuickBooksReplayJob marks a queued or running replay job canceled. The
// worker rechecks the job status inside every posting transaction, so a running
// replay stops before its next transaction commits.
func (s *Service) CancelQuickBooksReplayJob(ctx context.Context, actor *access.Principal, companyID, jobID string) (QuickBooksJobView, error) {
	if s == nil || s.app == nil || s.authorizer == nil {
		return QuickBooksJobView{}, access.ErrInvalidActor
	}
	var view QuickBooksJobView
	err := s.app.RunInTransaction(func(txApp core.App) error {
		tenant, err := s.authorizer.AuthorizeInTx(txApp, actor, companyID, wizardAuthOptions)
		if err != nil {
			return err
		}
		job, err := txApp.FindFirstRecordByFilter(
			CollectionJobs,
			"id = {:id} && company = {:company}",
			dbx.Params{"id": strings.TrimSpace(jobID), "company": tenant.Company.Id},
		)
		if err != nil || job == nil {
			return ErrJobNotFound
		}
		switch job.GetString("status") {
		case JobStatusQueued, JobStatusRunning:
		default:
			view = projectQuickBooksJob(job)
			return nil
		}
		nowUTC := time.Now().UTC()
		job.Set("status", JobStatusCanceled)
		job.Set("canceled_at", nowUTC)
		job.Set("last_error", "canceled by operator")
		if err := txApp.Save(job); err != nil {
			return fmt.Errorf("cancel replay job: %w", err)
		}
		view = projectQuickBooksJob(job)
		return nil
	})
	return view, err
}

func (s *Service) cancelQuickBooksJob(companyID, jobID, reason string) (QuickBooksJobView, error) {
	var view QuickBooksJobView
	_ = s.app.RunInTransaction(func(txApp core.App) error {
		job, err := txApp.FindFirstRecordByFilter(
			CollectionJobs,
			"id = {:id} && company = {:company}",
			dbx.Params{"id": jobID, "company": companyID},
		)
		if err != nil || job == nil {
			return nil
		}
		job.Set("status", JobStatusCanceled)
		job.Set("canceled_at", time.Now().UTC())
		job.Set("last_error", reason)
		if err := txApp.Save(job); err != nil {
			return err
		}
		view = projectQuickBooksJob(job)
		return nil
	})
	return view, nil
}

func (s *Service) failQuickBooksJob(companyID, jobID string, runErr error) (QuickBooksJobView, error) {
	var view QuickBooksJobView
	_ = s.app.RunInTransaction(func(txApp core.App) error {
		job, err := txApp.FindFirstRecordByFilter(
			CollectionJobs,
			"id = {:id} && company = {:company}",
			dbx.Params{"id": jobID, "company": companyID},
		)
		if err != nil || job == nil {
			return nil
		}
		msg := runErr.Error()
		if len(msg) > 4000 {
			msg = msg[:4000]
		}
		job.Set("status", JobStatusFailed)
		job.Set("last_error", msg)
		if err := txApp.Save(job); err != nil {
			return err
		}
		view = projectQuickBooksJob(job)
		return nil
	})
	return view, runErr
}

func cancelActiveRunJobsInTx(txApp core.App, companyID, runID string, nowUTC time.Time, reason string) error {
	jobs, err := txApp.FindRecordsByFilter(
		CollectionJobs,
		"company = {:company} && run = {:run} && (status = 'queued' || status = 'running')",
		"",
		100,
		0,
		dbx.Params{"company": companyID, "run": runID},
	)
	if err != nil {
		return fmt.Errorf("load active jobs to fence: %w", err)
	}
	for _, job := range jobs {
		job.Set("status", JobStatusCanceled)
		job.Set("canceled_at", nowUTC)
		job.Set("last_error", reason)
		if err := txApp.Save(job); err != nil {
			return fmt.Errorf("cancel fenced job %s: %w", job.Id, err)
		}
	}
	return nil
}

func projectQuickBooksJob(rec *core.Record) QuickBooksJobView {
	var resRaw json.RawMessage
	if raw := strings.TrimSpace(rec.GetString("result")); raw != "" && raw != "null" {
		resRaw = json.RawMessage(raw)
	}
	return QuickBooksJobView{
		ID:            rec.Id,
		RunID:         rec.GetString("run"),
		Kind:          rec.GetString("kind"),
		Status:        rec.GetString("status"),
		FencingToken:  rec.GetInt("fencing_token"),
		ProgressTotal: rec.GetInt("progress_total"),
		ProgressDone:  rec.GetInt("progress_done"),
		Attempts:      rec.GetInt("attempts"),
		MaxAttempts:   rec.GetInt("max_attempts"),
		LastError:     rec.GetString("last_error"),
		Result:        resRaw,
		StartedAt:     rec.GetString("started_at"),
		CompletedAt:   rec.GetString("completed_at"),
		CanceledAt:    rec.GetString("canceled_at"),
		Created:       rec.GetString("created"),
		Updated:       rec.GetString("updated"),
	}
}
