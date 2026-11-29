package migrations

import (
	"reflect"
	"testing"
)

func TestCombinedBalanceSheetSectionUpgradePreservesMemberships(t *testing.T) {
	lines := []combinedMigrationLine{
		{Type: "asset", Subtype: "bank"},
		{Type: "asset", Subtype: "fixed_asset"},
		{Type: "asset"},
		{Type: "equity", Subtype: "retained_earnings"},
	}
	before := []combinedMigrationSection{
		{Name: "Resources", Bucket: "assets", Lines: []int{1, 2, 0}},
		{Name: "Retained", Bucket: "equity", Lines: []int{3}},
	}
	want := []combinedMigrationSection{
		{Name: "Resources", Bucket: "fixed_asset", Lines: []int{1}},
		{Name: "Resources", Bucket: "asset", Lines: []int{2}},
		{Name: "Resources", Bucket: "bank", Lines: []int{0}},
		{Name: "Retained", Bucket: "retained_earnings", Lines: []int{3}},
	}
	got := upgradeCombinedBalanceSheetSections(lines, before)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("upgraded sections = %+v, want %+v", got, want)
	}
}
