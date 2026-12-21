package access_test

import (
	"errors"
	"testing"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/auth"
)

func TestRequireTwoFactorUsesLiveEnrollment(t *testing.T) {
	env := newTestEnv(t)

	coA := env.createCompany("TwoFA A", "twofa-a", true, true)
	coA.Set("require_two_factor", true)
	if err := env.app.Save(coA); err != nil {
		t.Fatal(err)
	}
	coB := env.createCompany("TwoFA B", "twofa-b", true, true)

	owner := env.createStaff("Owner", "twofa.owner@example.test", "en", true, true, false)
	owner.Set("two_factor_enrolled_at", time.Now().UTC())
	if err := env.app.Save(owner); err != nil {
		t.Fatal(err)
	}
	env.acceptAllCurrentLegal(owner.Id)
	env.createMembership(coA.Id, owner.Id, auth.RoleOwner, nil, true)
	env.createMembership(coB.Id, owner.Id, auth.RoleOwner, nil, true)

	p, err := env.access.ResolvePrincipal(env.app, owner)
	if err != nil {
		t.Fatal(err)
	}
	if !p.TwoFactorEnrolled {
		t.Fatal("expected resolved principal to be enrolled")
	}

	// (a) Chained authorization with the tenant-scoped principal succeeds.
	tenant, err := env.access.AuthorizeCompanyByID(env.app, p, coA.Id, access.CompanyAuthOptions{})
	if err != nil {
		t.Fatalf("enrolled owner AuthorizeCompanyByID: %v", err)
	}
	if !tenant.Principal.TwoFactorEnrolled {
		t.Fatal("tenant principal lost TwoFactorEnrolled")
	}
	if _, err := env.access.AuthorizeCompanyByID(env.app, tenant.Principal, coA.Id, access.CompanyAuthOptions{}); err != nil {
		t.Fatalf("chained AuthorizeCompanyByID: %v", err)
	}
	if err := env.app.RunInTransaction(func(txApp core.App) error {
		_, err := env.access.AuthorizeInTx(txApp, tenant.Principal, coA.Id, access.CompanyAuthOptions{})
		return err
	}); err != nil {
		t.Fatalf("chained AuthorizeInTx: %v", err)
	}
	if _, err := env.access.AuthorizeCombinedReport(env.app, p, []string{coA.Id, coB.Id}); err != nil {
		t.Fatalf("enrolled AuthorizeCombinedReport: %v", err)
	}

	// (b) Clearing enrollment in the DB wins over the stale principal flag.
	owner.Set("two_factor_enrolled_at", "")
	if err := env.app.Save(owner); err != nil {
		t.Fatal(err)
	}
	if !p.TwoFactorEnrolled {
		t.Fatal("test expects a stale principal")
	}
	if _, err := env.access.AuthorizeCompanyByID(env.app, p, coA.Id, access.CompanyAuthOptions{}); !errors.Is(err, access.ErrTwoFactorEnrollmentRequired) {
		t.Fatalf("stale principal err = %v, want ErrTwoFactorEnrollmentRequired", err)
	}
	if _, err := env.access.AuthorizeCompanyByID(env.app, tenant.Principal, coA.Id, access.CompanyAuthOptions{}); !errors.Is(err, access.ErrTwoFactorEnrollmentRequired) {
		t.Fatalf("stale tenant principal err = %v, want ErrTwoFactorEnrollmentRequired", err)
	}
	// Company B does not require 2FA.
	if _, err := env.access.AuthorizeCompanyByID(env.app, p, coB.Id, access.CompanyAuthOptions{}); err != nil {
		t.Fatalf("company without 2FA requirement: %v", err)
	}

	// (c) Combined reports refuse when any constituent requires 2FA.
	if _, err := env.access.AuthorizeCombinedReport(env.app, p, []string{coB.Id, coA.Id}); !errors.Is(err, access.ErrTwoFactorEnrollmentRequired) {
		t.Fatalf("combined report err = %v, want ErrTwoFactorEnrollmentRequired", err)
	}
	if _, err := env.access.AuthorizeCombinedReport(env.app, p, []string{coB.Id}); err != nil {
		t.Fatalf("combined report without 2FA company: %v", err)
	}
}
