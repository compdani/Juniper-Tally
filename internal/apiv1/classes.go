package apiv1

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"
	"github.com/compdani/lineledger/internal/access"
)

const classesPath = "/classes"

// registerClassRoutes mounts the read-only class list. Machine clients need it
// to find the class_id for a document line; classes are managed in the web app.
func registerClassRoutes(v1 *router.RouterGroup[*core.RequestEvent], keys *Keys, limits *requestLimits) {
	v1.GET(classesPath, resourceRoute(keys, limits, "classes", false, listClasses))
	v1.GET(classesPath+"/{id}", resourceRoute(keys, limits, "classes", false, showClass))
}

type classResource struct {
	ID       int64  `db:"id" json:"id"`
	Name     string `db:"name" json:"name"`
	IsActive bool   `db:"is_active" json:"is_active"`
}

const classSelect = "SELECT public_id AS id, name, is_active FROM " + collectionClassifications

func showClass(e *core.RequestEvent, app core.App, tenant *access.AuthorizedTenant, _ *access.Access) (int, any, error) {
	id, err := bankingPublicID(e.Request.PathValue("id"))
	if err != nil {
		return 0, nil, err
	}
	var class classResource
	err = app.DB().NewQuery(classSelect + " WHERE company = {:company} AND public_id = {:id}").
		Bind(dbx.Params{"company": tenant.Company.Id, "id": id}).WithContext(e.Request.Context()).One(&class)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil, access.ErrCrossTenantRecord
	}
	if err != nil {
		return 0, nil, err
	}
	return http.StatusOK, envelope{Data: class}, nil
}

func listClasses(e *core.RequestEvent, app core.App, tenant *access.AuthorizedTenant, _ *access.Access) (int, any, error) {
	query := e.Request.URL.Query()
	pager := newPagination(e)
	where := " WHERE company = {:company}"
	params := dbx.Params{"company": tenant.Company.Id}
	if search := strings.TrimSpace(query.Get("search")); search != "" {
		where += " AND name LIKE {:search}"
		params["search"] = "%" + search + "%"
	}
	if err := app.DB().NewQuery("SELECT COUNT(*) FROM " + collectionClassifications + where).
		Bind(params).WithContext(e.Request.Context()).Row(&pager.total); err != nil {
		return 0, nil, err
	}
	items := make([]classResource, 0)
	if pager.page <= pager.lastPage() {
		params["limit"] = pager.perPage
		params["offset"] = (pager.page - 1) * pager.perPage
		if err := app.DB().NewQuery(classSelect + where + " ORDER BY " + paymentMethodSQLSort(query) + " LIMIT {:limit} OFFSET {:offset}").
			Bind(params).WithContext(e.Request.Context()).All(&items); err != nil {
			return 0, nil, err
		}
	}
	return http.StatusOK, pager.response(items, len(items)), nil
}
