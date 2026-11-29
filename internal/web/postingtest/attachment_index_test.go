package postingtest

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/compdani/lineledger/internal/auth"
)

func TestAttachmentIndexSearchDescriptionAndFolderExclusion(t *testing.T) {
	env := newDocumentsInboxEnv(t)
	base := "/api/lineledger/companies/juniper-us"
	env.insertAccount(1000, "1000", "Operating Chequing", "asset", "bank")
	customer := env.insertContact(700, "Acme Customer", false, false)
	invoice := env.saveRecord("invoices", map[string]any{
		"public_id": 700, "company": env.company.Id, "contact": customer.Id, "invoice_no": "INV-77",
		"invoice_date": "2026-06-01", "due_date": "2026-07-01", "status": "draft",
		"subtotal_cents": 1000, "total_cents": 1000,
	})
	attachment := env.saveRecord("attachments", map[string]any{
		"company": env.company.Id, "attachable_type": "invoice", "attachable_id": 700,
		"disk": "local", "original_filename": "signed-contract.pdf",
		"mime_type": "application/pdf", "size_bytes": 2048, "uploaded_by": env.owner.Id,
	})
	_ = attachment
	_ = invoice
	folder := readJSONBody[map[string]any](t, env.doJSON(http.MethodPost, base+"/documents/folders",
		`{"name":"HR"}`, env.ownerTok, http.StatusCreated))
	folderID := int64(folder["id"].(float64))
	env.uploadFiles(env.attachmentPath("document_folder", folderID), "files", env.ownerTok,
		map[string][]byte{"handbook.pdf": []byte("%PDF-1.4 handbook")}, http.StatusCreated)

	index := readJSONBody[struct {
		Items []struct {
			ID               string `json:"id"`
			OriginalFilename string `json:"original_filename"`
			DocumentType     string `json:"document_type"`
			DocumentID       int64  `json:"document_id"`
			Description      string `json:"description"`
			UploadedByName   string `json:"uploaded_by_name"`
		} `json:"items"`
		Total int64 `json:"total"`
	}](t, env.doJSON(http.MethodGet, base+"/documents/attached", "", env.ownerTok, http.StatusOK))
	if index.Total != 1 || len(index.Items) != 1 || index.Items[0].OriginalFilename != "signed-contract.pdf" ||
		index.Items[0].DocumentType != "invoice" || index.Items[0].DocumentID != 700 {
		t.Fatalf("attachment index = %+v", index)
	}
	if strings.Contains(mustJSON(t, index), "handbook.pdf") {
		t.Fatalf("folder document leaked into the attachment index: %s", mustJSON(t, index))
	}

	searched := readJSONBody[struct {
		Items []struct {
			OriginalFilename string `json:"original_filename"`
		} `json:"items"`
	}](t, env.doJSON(http.MethodGet, base+"/documents/attached?q=contract", "", env.ownerTok, http.StatusOK))
	if len(searched.Items) != 1 || searched.Items[0].OriginalFilename != "signed-contract.pdf" {
		t.Fatalf("search = %+v", searched.Items)
	}
	empty := readJSONBody[struct {
		Items []any `json:"items"`
	}](t, env.doJSON(http.MethodGet, base+"/documents/attached?q=nothing-matches", "", env.ownerTok, http.StatusOK))
	if len(empty.Items) != 0 {
		t.Fatalf("empty search = %+v", empty.Items)
	}

	updated := readJSONBody[struct {
		Description string `json:"description"`
	}](t, env.doJSON(http.MethodPut, base+"/documents/attachments/"+index.Items[0].ID,
		`{"description":"Customer purchase order"}`, env.ownerTok, http.StatusOK))
	if updated.Description != "Customer purchase order" {
		t.Fatalf("description = %+v", updated)
	}
	reloaded := readJSONBody[struct {
		Items []struct {
			Description string `json:"description"`
		} `json:"items"`
	}](t, env.doJSON(http.MethodGet, base+"/documents/attached", "", env.ownerTok, http.StatusOK))
	if len(reloaded.Items) != 1 || reloaded.Items[0].Description != "Customer purchase order" {
		t.Fatalf("description reload = %+v", reloaded.Items)
	}

	// A Documents member without the source record's section still reaches the
	// index, matching Laravel's AttachmentAccess rule; a member without Documents
	// cannot.
	_, documentsTok := env.createStaff(env.company, "Dana Documents", "dana-attach@example.test", auth.RoleCustom, []string{"documents"})
	env.doJSON(http.MethodGet, base+"/documents/attached", "", documentsTok, http.StatusOK)
	_, customersTok := env.createStaff(env.company, "Cara Customers", "cara-attach@example.test", auth.RoleCustom, []string{"customers"})
	env.doJSON(http.MethodGet, base+"/documents/attached", "", customersTok, http.StatusForbidden)
}

func mustJSON(t *testing.T, value any) string {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
