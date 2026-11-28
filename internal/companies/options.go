package companies

import "fmt"

// SelectOption is one value/label pair for the setup and settings pickers.
type SelectOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// CurrencyOption is one selectable home currency.
type CurrencyOption struct {
	Code  string `json:"code"`
	Name  string `json:"name"`
	Label string `json:"label"`
}

// SetupDefaults are the values the wizard pre-fills.
type SetupDefaults struct {
	Country              string `json:"country"`
	CurrencyCode         string `json:"currency_code"`
	FiscalYearStartMonth int    `json:"fiscal_year_start_month"`
	AccountingBasis      string `json:"accounting_basis"`
	Timezone             string `json:"timezone"`
}

// SetupOptions is the US-only company creation picker payload.
type SetupOptions struct {
	Country               string            `json:"country"`
	CountryLabel          string            `json:"country_label"`
	Regions               []RegionOption    `json:"regions"`
	Currencies            []CurrencyOption  `json:"currencies"`
	FiscalYearStartMonths []SelectOption    `json:"fiscal_year_start_months"`
	Timezones             []TimezoneOption  `json:"timezones"`
	RegionTimezones       map[string]string `json:"region_timezones"`
	AccountingBases       []SelectOption    `json:"accounting_bases"`
	Defaults              SetupDefaults     `json:"defaults"`
}

// currencyCatalog mirrors App\Support\Currency::selectable() order.
var currencyCatalog = []CurrencyOption{
	{Code: "CAD", Name: "Canadian Dollar"},
	{Code: "USD", Name: "US Dollar"},
	{Code: "EUR", Name: "Euro"},
	{Code: "GBP", Name: "British Pound"},
	{Code: "AUD", Name: "Australian Dollar"},
	{Code: "NZD", Name: "New Zealand Dollar"},
	{Code: "CHF", Name: "Swiss Franc"},
	{Code: "MXN", Name: "Mexican Peso"},
	{Code: "INR", Name: "Indian Rupee"},
	{Code: "SGD", Name: "Singapore Dollar"},
	{Code: "HKD", Name: "Hong Kong Dollar"},
	{Code: "CNY", Name: "Chinese Yuan"},
	{Code: "ZAR", Name: "South African Rand"},
	{Code: "BRL", Name: "Brazilian Real"},
	{Code: "SEK", Name: "Swedish Krona"},
	{Code: "NOK", Name: "Norwegian Krone"},
	{Code: "DKK", Name: "Danish Krone"},
}

// Options returns the setup picker data. The caller is an authorized staff
// user with no company yet.
func Options() SetupOptions {
	currencies := make([]CurrencyOption, len(currencyCatalog))
	for i, currency := range currencyCatalog {
		currency.Label = fmt.Sprintf("%s — %s", currency.Code, currency.Name)
		currencies[i] = currency
	}
	months := make([]SelectOption, len(FiscalYearStartMonths))
	for i, label := range FiscalYearStartMonths {
		months[i] = SelectOption{Value: fmt.Sprintf("%d", i+1), Label: label}
	}
	regionTimezones := make(map[string]string, len(USRegions))
	for _, region := range USRegions {
		regionTimezones[region.Code] = DefaultTimezone(region.Code)
	}
	return SetupOptions{
		Country:               CountryUS,
		CountryLabel:          "United States",
		Regions:               USRegions,
		Currencies:            currencies,
		FiscalYearStartMonths: months,
		Timezones:             Timezones,
		RegionTimezones:       regionTimezones,
		AccountingBases: []SelectOption{
			{Value: BasisAccrual, Label: "Accrual basis"},
			{Value: BasisCash, Label: "Cash basis"},
		},
		Defaults: SetupDefaults{
			Country:              CountryUS,
			CurrencyCode:         DefaultCurrency,
			FiscalYearStartMonth: 1,
			AccountingBasis:      BasisAccrual,
			Timezone:             DefaultTimezone(""),
		},
	}
}
