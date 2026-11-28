package reporting

import (
	"context"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/audit"
)

func AuditLog(ctx context.Context, app core.App, tenant *access.AuthorizedTenant, p Parameters) ([]Table, error) {
	collection, date, kind, order, search := audit.CollectionAuditRows, "occurred_at", "action", "sequence DESC",
		"(action LIKE {:search} OR resource_type LIKE {:search} OR hash_input LIKE {:search})"
	security := p.View == "security"
	if security {
		collection, date, kind, order, search = "security_events", "recorded_at", "event", "recorded_at DESC, id DESC",
			"(event LIKE {:search} OR ip_address LIKE {:search} OR attempted_email LIKE {:search})"
	}
	local, err := time.LoadLocation(tenant.Company.GetString("timezone"))
	if err != nil {
		local = time.UTC
	}
	start, _ := time.ParseInLocation(time.DateOnly, p.Start, local)
	end, _ := time.ParseInLocation(time.DateOnly, p.End, local)
	const storageDate = "2006-01-02 15:04:05.000Z"
	bind := dbx.Params{"company": tenant.Company.Id, "start": start.UTC().Format(storageDate), "end": end.AddDate(0, 0, 1).UTC().Format(storageDate)}
	where := "company = {:company} AND " + date + " >= {:start} AND " + date + " < {:end}"
	if p.Source != "" {
		where += " AND " + kind + " = {:source}"
		bind["source"] = p.Source
	}
	if p.Search != "" {
		where += " AND " + search
		bind["search"] = "%" + p.Search + "%"
	}
	var total int
	err = app.DB().NewQuery("SELECT COUNT(*) FROM " + collection + " WHERE " + where).Bind(bind).WithContext(ctx).Row(&total)
	if err != nil {
		return nil, err
	}
	fields := "occurred_at AS recorded_at, action AS event, CAST(sequence AS INTEGER) AS sequence, resource_type, resource_id, actor_collection, actor_id, payload"
	if security {
		fields = "recorded_at, event, 0 AS sequence, '' AS resource_type, '' AS resource_id, actor_collection, actor_id, COALESCE(metadata, '') AS payload, ip_address, attempted_email"
	}
	query := "SELECT " + fields + " FROM " + collection + " WHERE " + where + " ORDER BY " + order
	if p.PerPage > 0 {
		start, end := pageBounds(total, p)
		query += " LIMIT {:limit} OFFSET {:offset}"
		bind["limit"], bind["offset"] = end-start, start
	}
	var rows []struct {
		Date            string `db:"recorded_at"`
		Kind            string `db:"event"`
		Seq             int64  `db:"sequence"`
		Type            string `db:"resource_type"`
		ID              string `db:"resource_id"`
		Actor           string `db:"actor_id"`
		ActorCollection string `db:"actor_collection"`
		Data            string `db:"payload"`
		IP              string `db:"ip_address"`
		Email           string `db:"attempted_email"`
	}
	if err := app.DB().NewQuery(query).Bind(bind).WithContext(ctx).All(&rows); err != nil {
		return nil, err
	}
	table := newTable("accounting", Column{"sequence", "Sequence", Integer}, Column{"recorded_at", "Recorded At", Text},
		Column{"event", "Action", Text}, Column{"resource_type", "Target Type", Text}, Column{"resource_id", "Target ID", Text},
		Column{"actor_collection", "Actor Collection", Text}, Column{"actor", "Actor", Text}, Column{"payload", "Payload", Text})
	if security {
		table = newTable("security", Column{"recorded_at", "Recorded At", Text}, Column{"event", "Event", Text},
			Column{"actor_collection", "Actor Collection", Text}, Column{"actor", "Actor", Text}, Column{"ip", "IP Address", Text},
			Column{"email", "Attempted Email", Text}, Column{"payload", "Metadata", Text})
	}
	for _, row := range rows {
		values := map[string]any{"recorded_at": row.Date, "event": row.Kind, "actor": row.Actor,
			"actor_collection": row.ActorCollection, "payload": row.Data}
		if security {
			values["ip"], values["email"] = row.IP, row.Email
		} else {
			values["sequence"], values["resource_type"], values["resource_id"] = row.Seq, row.Type, row.ID
		}
		table.Rows = append(table.Rows, Row{Values: values})
	}
	table.Totals = map[string]any{"count": total}
	return []Table{table}, nil
}
