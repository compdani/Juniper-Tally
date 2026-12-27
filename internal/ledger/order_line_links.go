package ledger

import "ganigeorgiev.com/pocketbase/pocketbase/core"

// keepOrderLineLinks carries sales or purchase order links over when an edit
// replaces an invoice's or bill's lines. Without them the order would count the
// quantity as still open. A caller that names the saved lines decides the match.
// Callers that don't, such as the public API, are matched by item, account and
// description, then by item and account.
func keepOrderLineLinks(previous []*core.Record, field string, inputs []DocumentLineInput, lines []validatedDocLine) {
	byID := make(map[int64]*core.Record, len(previous))
	for _, rec := range previous {
		byID[rec.GetInt64("public_id")] = rec
	}
	used := make(map[string]bool, len(previous))
	named := false
	for i := range lines {
		if i >= len(inputs) || inputs[i].ID == 0 {
			continue
		}
		if rec := byID[inputs[i].ID]; rec != nil && !used[rec.Id] {
			named, used[rec.Id] = true, true
			lines[i].orderLineRecordID = rec.GetString(field)
		}
	}
	if named {
		return
	}
	for _, sameText := range []bool{true, false} {
		for i := range lines {
			ln := &lines[i]
			if ln.orderLineRecordID != "" || !sameText && ln.itemRecordID == "" {
				continue
			}
			for _, rec := range previous {
				if used[rec.Id] || rec.GetString(field) == "" ||
					rec.GetString("item") != ln.itemRecordID || rec.GetString("account") != ln.account.Id ||
					sameText && rec.GetString("description") != ln.description {
					continue
				}
				used[rec.Id] = true
				ln.orderLineRecordID = rec.GetString(field)
				break
			}
		}
	}
}
