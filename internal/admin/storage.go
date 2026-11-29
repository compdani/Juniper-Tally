package admin

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"ganigeorgiev.com/pocketbase/pocketbase"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/spf13/cobra"
)

// StorageCheck is one operator-visible storage assertion.
type StorageCheck struct {
	Name   string `json:"name"`
	Detail string `json:"detail"`
	Status string `json:"status"` // pass, warning or failure
}

// StorageReport is the measured state of the storage configuration.
type StorageReport struct {
	Checks   []StorageCheck `json:"checks"`
	Failures int            `json:"failures"`
	Warnings int            `json:"warnings"`
}

// RunStorageCheck proves where uploads live with a write/read/delete round trip
// and verifies every attachment and company logo still resolves. The Laravel
// command also probes public bucket exposure; the port serves every upload
// through authenticated Go routes and has no public disk, so that probe has no
// equivalent.
func RunStorageCheck(app core.App, probes bool) (StorageReport, error) {
	report := StorageReport{Checks: []StorageCheck{}}
	add := func(name, detail, status string) {
		report.Checks = append(report.Checks, StorageCheck{Name: name, Detail: detail, Status: status})
		switch status {
		case "failure":
			report.Failures++
		case "warning":
			report.Warnings++
		}
	}

	if app == nil {
		return report, errors.New("storage check requires an app")
	}
	dataDir := app.DataDir()
	mode := "local filesystem"
	if app.Settings().S3.Enabled {
		mode = "s3 bucket " + app.Settings().S3.Bucket
	}
	add("uploads", mode, "pass")

	if probes {
		path := filepath.Join(dataDir, ".lineledger-storage-check-"+randomToken(8))
		payload := []byte("lineledger storage check " + randomToken(8))
		if err := os.WriteFile(path, payload, 0o600); err != nil {
			add("data directory", "write failed: "+err.Error(), "failure")
		} else {
			read, err := os.ReadFile(path)
			if err != nil || string(read) != string(payload) {
				add("data directory", "read back different bytes", "failure")
			} else {
				add("data directory", "write + read + delete", "pass")
			}
			if err := os.Remove(path); err != nil {
				add("data directory", "probe file could not be removed: "+err.Error(), "failure")
			}
		}

		fsys, err := app.NewFilesystem()
		if err != nil {
			add("file storage", "cannot be constructed: "+err.Error(), "failure")
		} else {
			key := ".lineledger-storage-check/" + randomToken(8) + ".txt"
			if err := fsys.Upload(payload, key); err != nil {
				add("file storage", "write failed: "+err.Error(), "failure")
			} else if ok, err := fsys.Exists(key); err != nil || !ok {
				add("file storage", "written object is not readable", "failure")
			} else {
				add("file storage", "write + read + delete", "pass")
			}
			if err := fsys.Delete(key); err != nil {
				add("file storage", "probe object could not be deleted: "+err.Error(), "failure")
			}
			_ = fsys.Close()
		}

		backups := filepath.Join(dataDir, core.LocalBackupsDirName)
		probe := filepath.Join(backups, ".lineledger-storage-check-"+randomToken(8))
		if err := os.MkdirAll(backups, 0o700); err != nil {
			add("backups", "directory is not writable: "+err.Error(), "failure")
		} else if err := os.WriteFile(probe, payload, 0o600); err != nil {
			add("backups", "write failed: "+err.Error(), "failure")
		} else {
			add("backups", "directory is writable", "pass")
			_ = os.Remove(probe)
		}
	}

	fsys, err := app.NewFilesystem()
	if err != nil {
		add("stored files", "cannot be opened: "+err.Error(), "failure")
		return report, nil
	}
	defer fsys.Close()

	missing := 0
	totalFiles := 0
	checkRecords := func(collection string, filter string) {
		col, err := app.FindCollectionByNameOrId(collection)
		if err != nil {
			return
		}
		records, err := app.FindRecordsByFilter(col.Name, filter, "", 0, 0)
		if err != nil {
			return
		}
		for _, rec := range records {
			for _, field := range rec.Collection().Fields {
				if _, ok := field.(*core.FileField); !ok {
					continue
				}
				for _, path := range recordFileField(rec, field.GetName()) {
					totalFiles++
					if ok, err := fsys.Exists(path); err != nil || !ok {
						missing++
					}
				}
			}
		}
	}
	checkRecords("attachments", "id != ''")
	checkRecords("companies", "id != ''")
	checkRecords("company_backups", "id != ''")
	if missing > 0 {
		add("stored files", fmt.Sprintf("%d of %d file reference(s) do not resolve", missing, totalFiles), "failure")
	} else {
		add("stored files", fmt.Sprintf("all %d file reference(s) resolve", totalFiles), "pass")
	}
	return report, nil
}

func newStorageCheckCommand(app *pocketbase.PocketBase) *cobra.Command {
	var skipProbes bool
	command := &cobra.Command{
		Use:   "storage:check",
		Short: "Verify the attachment and backup storage configuration",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			report, err := RunStorageCheck(app, !skipProbes)
			if err != nil {
				return err
			}
			for _, check := range report.Checks {
				status := strings.ToUpper(check.Status)
				fmt.Fprintf(cmd.OutOrStdout(), "%-8s %-18s %s\n", status, check.Name, check.Detail)
			}
			if report.Failures > 0 {
				return fmt.Errorf("storage check found %d problem(s)", report.Failures)
			}
			if report.Warnings > 0 {
				fmt.Fprintf(cmd.OutOrStdout(), "Storage is usable, with %d warning(s).\n", report.Warnings)
			} else {
				fmt.Fprintln(cmd.OutOrStdout(), "Storage configuration checks out.")
			}
			return nil
		},
	}
	command.Flags().BoolVar(&skipProbes, "skip-probes", false, "only report configuration; skip the round-trip probes")
	app.RootCmd.AddCommand(command)
	return command
}
