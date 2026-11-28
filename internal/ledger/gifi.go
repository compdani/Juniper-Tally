package ledger

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"github.com/compdani/lineledger/internal/access"
	"golang.org/x/text/unicode/norm"
)

var ErrGIFIExport = errors.New("cannot export GIFI")

// Amount-bearing codes from App\Support\Gifi\GifiCatalog.
var gifiCodes = []string{
	"1000", "1001", "1060", "1061", "1067", "1120", "1180", "1240", "1300", "1480",
	"1484", "1600", "1680", "1681", "1740", "1741", "1742", "1743", "1774", "1775",
	"1918", "1919", "2010", "2012", "2300", "2360", "2420", "2600", "2620", "2680",
	"2700", "2780", "2960", "3140", "3220", "3240", "3300", "3320", "3500", "3520",
	"3540", "3600", "8000", "8090", "8140", "8210", "8230", "8320", "8360", "8457",
	"8518", "8520", "8570", "8590", "8620", "8670", "8690", "8710", "8714", "8810",
	"8860", "8910", "8960", "9060", "9130", "9180", "9200", "9220", "9224", "9270",
	"9281",
}

var corporationAccountNumber = regexp.MustCompile(`^(\d{9})(?:[A-Z]{2}\d{4})?$`)

type GIFIFile struct {
	Filename string
	Content  []byte
}

func (s *Service) ExportGIFI(ctx context.Context, principal *access.Principal, company, from, through, version string, createdAt time.Time) (GIFIFile, error) {
	start, err := ParseDateOnly(from)
	if err != nil {
		return GIFIFile{}, err
	}
	end, err := ParseDateOnly(through)
	if err != nil {
		return GIFIFile{}, err
	}

	var file GIFIFile
	err = s.app.RunInTransaction(func(tx core.App) error {
		tenant, err := s.authorizer.AuthorizeInTx(tx, principal, company, trialBalanceAuthOptions)
		if err != nil {
			return err
		}
		month, err := companyFiscalYearStartMonth(tenant.Company)
		if err != nil {
			return err
		}
		if start != fiscalYearStartDate(end, month) {
			return fmt.Errorf("%w: the period must start on the first day of the fiscal year", ErrGIFIExport)
		}
		startTime, _ := time.Parse(time.DateOnly, string(start))
		txService := NewService(tx, s.authorizer)
		cumulative, err := txService.TrialBalance(ctx, principal, company, string(end))
		if err != nil {
			return err
		}
		previous, err := txService.TrialBalance(ctx, principal, company, startTime.AddDate(0, 0, -1).Format(time.DateOnly))
		if err != nil {
			return err
		}
		accounts, err := tx.FindRecordsByFilter(CollectionAccounts, "company = {:company}", "code, public_id", 0, 0, dbx.Params{"company": company})
		if err != nil {
			return err
		}
		amounts, err := buildGIFIAmounts(accounts, cumulative, previous)
		if err != nil {
			return err
		}
		endTime, _ := time.Parse(time.DateOnly, string(end))
		loc := time.UTC
		if tz, err := time.LoadLocation(tenant.Company.GetString("timezone")); err == nil {
			loc = tz
		}
		file = GIFIFile{
			Filename: fmt.Sprintf("%s-gifi-%s.gfi", tenant.Company.GetString("slug"), end),
			Content:  encodeGIFI(tenant.Company, amounts, endTime, createdAt.In(loc), version),
		}
		return nil
	})
	return file, err
}

func buildGIFIAmounts(accounts []*core.Record, cumulative, previous TrialBalance) (map[string]Cents, error) {
	rawByID := func(report TrialBalance) map[int64]Cents {
		amounts := make(map[int64]Cents, len(report.Accounts))
		for _, account := range report.Accounts {
			amounts[account.ID] = account.DebitCents - account.CreditCents
		}
		return amounts
	}
	eoy, prior := rawByID(cumulative), rawByID(previous)
	var priorIncome, currentIncome Cents
	var retainedCode string
	var hasRetained bool
	amounts := make(map[string]Cents)
	for _, account := range accounts {
		id := account.GetInt64("public_id")
		full, before := eoy[id], prior[id]
		if account.GetString("normal_balance") == "credit" {
			full, before = -full, -before
		}
		period, err := full.Sub(before)
		if err != nil {
			return nil, err
		}
		code := account.GetString("gifi_code")
		known := slices.Contains(gifiCodes, code)
		isIncome, isExpense := account.GetString("type") == "income", account.GetString("type") == "expense"
		if isIncome || isExpense {
			sign := Cents(1)
			if isExpense {
				sign = -1
			}
			if priorIncome, err = priorIncome.Add(sign * before); err != nil {
				return nil, err
			}
			if currentIncome, err = currentIncome.Add(sign * period); err != nil {
				return nil, err
			}
		}
		if !hasRetained && account.GetString("subtype") == accountSubtypeRetainedEarnings {
			hasRetained = true
			if known && code < "8000" {
				retainedCode = code
			}
		}
		if !known {
			balance := full
			if isIncome || isExpense {
				balance = period
			}
			if balance != 0 {
				return nil, fmt.Errorf("%w: assign a GIFI code to account %s", ErrGIFIExport, account.GetString("code"))
			}
			continue
		}
		value := full
		if code >= "8000" {
			value = period
		}
		if amounts[code], err = amounts[code].Add(value); err != nil {
			return nil, err
		}
	}
	if !hasRetained {
		retainedCode = "3600"
	}
	if retainedCode != "" {
		value, err := amounts[retainedCode].Add(priorIncome)
		if err != nil {
			return nil, err
		}
		amounts[retainedCode] = value
	}
	var err error
	if amounts["3600"], err = amounts["3600"].Add(currentIncome); err != nil {
		return nil, err
	}
	var net Cents
	for code, cents := range amounts {
		if code >= "8000" {
			continue
		}
		if code >= "2600" {
			cents = -cents
		}
		if net, err = net.Add(cents); err != nil {
			return nil, err
		}
	}
	if net != 0 {
		return nil, fmt.Errorf("%w: the balance sheet is out of balance", ErrGIFIExport)
	}
	return amounts, nil
}

func encodeGIFI(company *core.Record, amounts map[string]Cents, end, created time.Time, version string) []byte {
	name := company.GetString("legal_name")
	if name == "" {
		name = company.GetString("name")
	}
	var businessNumber string
	for _, field := range []string{"payroll_business_number", "tax_number"} {
		candidate := strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(company.GetString(field)))
		if match := corporationAccountNumber.FindStringSubmatch(candidate); len(match) != 0 {
			businessNumber = match[1] + "RC0001"
			break
		}
	}
	header := []string{
		"GIFI01", "0001", "ASCII", "-", "L", "LineLedger", "", "", "", "", "LineLedger", version, "02",
		businessNumber, name, "", company.GetString("address_line1") + " " + company.GetString("address_line2"),
		company.GetString("address_city"), strings.ToUpper(company.GetString("address_region")),
		strings.ToUpper(company.GetString("address_postal_code")), "", end.Format("20060102") + "0900",
		created.Format("200601021504"), "",
	}
	for i, field := range header {
		value := strings.Map(func(r rune) rune {
			switch {
			case r == '"' || unicode.IsSpace(r):
				return ' '
			case r >= 32 && r <= 126:
				return r
			default:
				return -1
			}
		}, norm.NFKD.String(field))
		header[i] = `"` + strings.Join(strings.Fields(value), " ") + `"`
	}
	var content strings.Builder
	fmt.Fprint(&content, strings.Join(header, ","), "\r\n")
	codes := make([]string, 0, len(amounts))
	for code, amount := range amounts {
		if amount != 0 {
			codes = append(codes, code)
		}
	}
	slices.Sort(codes)
	for _, code := range codes {
		amount := amounts[code]
		sign := ""
		if amount < 0 {
			sign, amount = "-", -amount
		}
		fmt.Fprintf(&content, "\"%s\",%s%d.%02d\r\n", code, sign, amount/100, amount%100)
	}
	return []byte(content.String())
}
