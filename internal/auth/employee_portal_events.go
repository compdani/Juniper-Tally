package auth

import "ganigeorgiev.com/pocketbase/pocketbase/core"

// RecordEmployeePortalInfoUpdated appends Laravel's
// employee_portal_info_updated security event. It records only the names of the
// changed address fields, never their values, the tax identifier or a bank
// account.
func RecordEmployeePortalInfoUpdated(app core.App, companyID, accountID, email, contactRef string, changed []string, ip, userAgent string) error {
	return saveSecurityEvent(app, nil, securityEventInput{
		Event:           EventEmployeePortalInfoUpdated,
		ActorCollection: CollectionEmployeePortal,
		ActorID:         accountID,
		CompanyID:       companyID,
		AttemptedEmail:  email,
		Metadata: map[string]any{
			"contact_id":             contactRef,
			"address_fields_changed": changed,
		},
		IPAddress: ip,
		UserAgent: userAgent,
	})
}

// RecordEmployeePortalLoggedOut records the server-side session revocation a
// portal logout performs.
func RecordEmployeePortalLoggedOut(app core.App, companyID, accountID, email, ip, userAgent string) error {
	return saveSecurityEvent(app, nil, securityEventInput{
		Event:           EventEmployeePortalLoggedOut,
		ActorCollection: CollectionEmployeePortal,
		ActorID:         accountID,
		CompanyID:       companyID,
		AttemptedEmail:  email,
		IPAddress:       ip,
		UserAgent:       userAgent,
	})
}
