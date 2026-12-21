package backup

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBackupFileLimitsFollowCollectionSchema(t *testing.T) {
	app := backupApp(t)
	tables, err := registry(app)
	check(t, err)
	limit := func(table, field string) int64 {
		for _, c := range tables[table].columns {
			if c.name == field {
				if c.kind != "file" {
					t.Fatalf("%s.%s is %s, not a file", table, field, c.kind)
				}
				return c.fileLimit()
			}
		}
		t.Fatalf("missing %s.%s", table, field)
		return 0
	}
	if got := limit("bank_statement_imports", "file"); got != 20<<20 {
		t.Fatalf("bank statement import limit = %d, want %d", got, 20<<20)
	}
	if got := limit("companies", "logo"); got != 2<<20 {
		t.Fatalf("company logo limit = %d, want %d", got, 2<<20)
	}

	// A 12 MiB bank statement is within its 20 MiB field limit, while the same
	// blob restored under a 2 MiB field is refused before anything is written.
	path := filepath.Join(t.TempDir(), "files.zip")
	f, err := os.Create(path)
	check(t, err)
	z := zip.NewWriter(f)
	w, err := z.CreateHeader(&zip.FileHeader{Name: "blob", Method: zip.Deflate})
	check(t, err)
	_, err = w.Write(bytes.Repeat([]byte{'x'}, 12<<20))
	check(t, err)
	check(t, z.Close())
	check(t, f.Close())
	rc, err := zip.OpenReader(path)
	check(t, err)
	defer rc.Close()
	a := &archive{ReadCloser: rc, files: map[string]*zip.File{"blob": rc.File[0]}}
	err = copyFiles(t.Context(), app, nil, a, "", []restoredFile{{key: "k", entry: "blob", maxSize: 2 << 20}}, nil)
	if err == nil || !strings.Contains(err.Error(), "size limit") {
		t.Fatalf("oversized restored file error = %v", err)
	}
	content, err := a.smallFile("blob", uint64(limit("bank_statement_imports", "file")))
	check(t, err)
	if len(content) != 12<<20 {
		t.Fatalf("bank statement content = %d bytes", len(content))
	}
}
