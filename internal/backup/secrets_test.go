package backup

import (
	"bytes"
	"encoding/base64"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"github.com/compdani/lineledger/internal/payroll"
)

func TestBackupEncryptedTaxFieldsRoundTripAndWrongKeyRollback(t *testing.T) {
	backupKey := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{12}, 32))
	t.Setenv(wrappingKeyEnv, backupKey)
	t.Setenv(payroll.TaxIDKeyEnvironment, strings.Repeat("s", 32))
	f := richCompany(t)
	profile, err := f.app.FindFirstRecordByFilter("employee_payroll_profiles", "company={:company}", dbx.Params{"company": f.company.Id})
	check(t, err)
	const personalTaxID = "321-54-8721"
	const companyTaxID = "84-6473821"
	sealed, err := payroll.EncryptTaxID(f.app.EncryptionEnv(), f.company.Id, profile.GetString("contact"), personalTaxID)
	check(t, err)
	profile.Set("tax_id_encrypted", sealed)
	check(t, f.app.Save(profile))
	f.company.Set("tax_number", companyTaxID)
	f.company.Set("stripe_account_id", "acct_source_marker")
	check(t, f.app.Save(f.company))
	file, keys := writeExport(t, f.app, f.company.Id)
	raw, err := os.ReadFile(file)
	check(t, err)
	for _, secret := range []string{personalTaxID, companyTaxID, sealed, "acct_source_marker", "Example!123456"} {
		if bytes.Contains(raw, []byte(secret)) {
			t.Fatal("export contained a protected field in the source encoding")
		}
	}

	dest := backupApp(t)
	newOwner, _ := fixtureUser(t, dest, "destination@example.test")
	before := entireState(t, dest)
	t.Setenv(payroll.TaxIDKeyEnvironment, strings.Repeat("d", 32))
	t.Setenv(wrappingKeyEnv, base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{5}, 32)))
	if _, err := Restore(t.Context(), dest, file, keys, newOwner.Id); err == nil || !strings.Contains(err.Error(), "backup encryption key") {
		t.Fatalf("wrong wrapping key was not refused: %v", err)
	}
	if after := entireState(t, dest); !reflect.DeepEqual(before, after) {
		t.Fatal("wrong wrapping key left state behind")
	}
	t.Setenv(wrappingKeyEnv, backupKey)
	restored, err := Restore(t.Context(), dest, file, keys, newOwner.Id)
	check(t, err)
	r, err := dest.FindRecordById("companies", restored.ID)
	check(t, err)
	if r.GetString("tax_number") != companyTaxID || r.GetString("stripe_account_id") != "" {
		t.Fatal("restored tax or payment settings are incorrect")
	}
	p, err := dest.FindFirstRecordByFilter("employee_payroll_profiles", "company={:company}", dbx.Params{"company": restored.ID})
	check(t, err)
	plain, err := payroll.DecryptTaxID(dest.EncryptionEnv(), restored.ID, p.GetString("contact"), p.GetString("tax_id_encrypted"))
	if must(t, plain, err) != personalTaxID || p.GetString("contact") == profile.GetString("contact") {
		t.Fatal("tax identity was not re-encrypted for the destination contact")
	}
}

func TestBackupRecoversInterruptedFilePublication(t *testing.T) {
	f := richCompany(t)
	ops := NewOperations(f.app, testPolicy, "")
	tables, err := registry(f.app)
	check(t, err)
	storage, err := f.app.NewFilesystem()
	check(t, err)
	defer storage.Close()
	const orphanCompany = "missingcompany1"
	const orphanAttachment = "missattachment1"
	key := fileKey(tables["attachments"], orphanAttachment, "receipt.pdf")
	var journal fileJournal
	check(t, journal.add(f.app, orphanCompany, key))
	check(t, storage.Upload(f.content, key))
	name := journal.f.Name()
	check(t, journal.f.Close())
	now := time.Now()
	check(t, os.Chtimes(name, now.Add(-2*time.Hour), now.Add(-2*time.Hour)))
	check(t, ops.Prune(now))
	if _, err := storage.GetReader(key); err == nil {
		t.Fatal("orphan file survived pruning")
	}
	if _, err := os.Stat(name); !os.IsNotExist(err) {
		t.Fatalf("cleanup journal remained: %v", err)
	}
}
