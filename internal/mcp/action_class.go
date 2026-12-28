package mcp

import (
	"encoding/json"
	"fmt"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/ledger"
)

// classChoice reads the class a row or proposal asks for. set is false when
// neither a class nor clear_class is given.
func classChoice(app core.App, t *access.AuthorizedTenant, args arguments) (id int64, set bool, err error) {
	remove := false
	if raw := args["clear_class"]; len(raw) > 0 && json.Unmarshal(raw, &remove) != nil {
		return 0, false, errInvalidArguments
	}
	id, err = resolveBankClass(app, t, "deposit", args)
	if err != nil {
		return 0, false, err
	}
	if remove && id != 0 {
		return 0, false, &actionError{"Use either a class or clear_class."}
	}
	return id, remove || id != 0, nil
}

func (s server) prepareClassEdits(app core.App, t *access.AuthorizedTenant, args arguments) (proposalPayload, error) {
	p := proposalPayload{Kind: "set_class"}
	rows := []arguments{{}}
	if raw := args["lines"]; len(raw) > 0 && string(raw) != "null" && (json.Unmarshal(args["lines"], &rows) != nil || len(rows) == 0 || len(rows) > 200) {
		return p, &actionError{"Provide 1 to 200 lines, or omit lines to change the whole transaction."}
	}
	shared, sharedSet, err := classChoice(app, t, args)
	if err != nil {
		return p, err
	}
	batch, err := s.newEditBatch(app, t, &p, args)
	if err != nil {
		return p, err
	}
	for i, row := range rows {
		for field := range row {
			switch field {
			case "account", "account_id", "entry_no", "line_number", "class", "class_id", "clear_class":
			default:
				return p, &actionError{"Only the class can be changed. Omit other transaction fields."}
			}
		}
		class, set, err := classChoice(app, t, row)
		if err != nil {
			return p, &actionError{fmt.Sprintf("Line %d: %s", i+1, err)}
		}
		if !set {
			if !sharedSet {
				return p, &actionError{"Provide class or class_id, or clear_class to remove it."}
			}
			class = shared
		}
		m, edit, err := batch.document(row)
		if err != nil {
			return p, err
		}
		if !takesClass(m.kind) {
			return p, &actionError{"Only deposits and checks take a class."}
		}
		var numbers []int
		if len(row["line_number"])+len(row["account"])+len(row["account_id"]) > 0 {
			n, err := m.selectLine(app, t, row)
			if err != nil {
				return p, err
			}
			numbers = []int{n}
		} else {
			for n, d := range m.details {
				if !receiptLine(d) {
					numbers = append(numbers, n+1)
				}
			}
			if len(numbers) == 0 {
				return p, &actionError{"This deposit has only receipt lines, which can't have a class."}
			}
		}
		for _, n := range numbers {
			if err := batch.addLine(m, edit, memoLine{Number: n, ClassID: class}); err != nil {
				return p, err
			}
		}
	}
	return p, nil
}

func receiptLine(d *core.Record) bool {
	return d.GetString("customer_receipt") != "" || d.GetString("sales_receipt") != ""
}

func (s server) previewClassEdits(app core.App, t *access.AuthorizedTenant, p proposalPayload) (string, error) {
	out := []string{"Change classes only. No repost or balance change."}
	name := func(record string) (string, error) {
		if record == "" {
			return "no class", nil
		}
		class, err := app.FindRecordById(ledger.CollectionClassifications, record)
		if err != nil || class.GetString("company") != t.Company.Id {
			return "", errInvalidArguments
		}
		return fmt.Sprintf("%s (ID %d)", class.GetString("name"), publicID(class)), nil
	}
	for _, edit := range p.MemoEdits {
		m, heading, err := s.reloadEdit(app, t, edit)
		if err != nil {
			return "", err
		}
		out = append(out, heading)
		changed := false
		var refs editRefs
		for _, line := range edit.Lines {
			d, j, label, err := m.reloadLine(app, t, line, &refs)
			if err != nil {
				return "", err
			}
			target := ""
			if line.ClassID != 0 {
				class, err := resolveByID(app, t, ledger.CollectionClassifications, line.ClassID)
				if err != nil || !class.GetBool("is_active") {
					return "", &actionError{"The class must be active."}
				}
				target = class.Id
			}
			old, posted := d.GetString("class"), j.GetString("class")
			before, err := name(old)
			if err != nil {
				return "", err
			}
			after, err := name(target)
			if err != nil {
				return "", err
			}
			if old == target && posted == target {
				out = append(out, label+": "+after+" (unchanged)")
				continue
			}
			changed = true
			if posted != old {
				journal, err := name(posted)
				if err != nil {
					return "", err
				}
				before += " (journal: " + journal + ")"
			}
			out = append(out, label+": "+before+" → "+after)
		}
		for _, d := range m.details {
			if receiptLine(d) {
				out = append(out, "Receipt lines can't have a class and stay as they are.")
				break
			}
		}
		if !changed {
			return "", &actionError{"Transaction " + m.entry.GetString("entry_no") + " already has the requested classes."}
		}
		if err := ledger.CheckMCPWriteLocks(app, t, m.entry.GetString("entry_date"), refs.accounts, refs.taxes); err != nil {
			return "", actionLedgerError(err)
		}
	}
	return editPreview(out)
}

func applyClassEdit(app core.App, t *access.AuthorizedTenant, e memoEdit) error {
	for _, line := range e.Lines {
		class := ""
		if line.ClassID != 0 {
			rec, err := resolveByID(app, t, ledger.CollectionClassifications, line.ClassID)
			if err != nil {
				return err
			}
			class = rec.Id
		}
		if err := saveEditField(app, t, e.Kind+"_lines", line.Source, "class", e.Kind+"_line", class); err != nil {
			return err
		}
		if err := saveEditField(app, t, "journal_lines", line.Posting, "class", "journal_line", class); err != nil {
			return err
		}
	}
	j, err := app.FindRecordById("journal_entries", e.Journal)
	if err != nil {
		return err
	}
	j.Set("revision", e.Revision+1)
	return app.Save(j)
}
