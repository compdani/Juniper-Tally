package migrations

import (
	"encoding/json"
	"fmt"
	"slices"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

type combinedMigrationLine struct {
	Type    string `json:"type"`
	Subtype string `json:"subtype"`
}

func (line combinedMigrationLine) anchor() string {
	if line.Subtype != "" {
		return line.Subtype
	}
	return line.Type
}

func migrationBalanceSheetBucket(line combinedMigrationLine) string {
	switch line.Type {
	case "asset":
		return "assets"
	case "liability":
		return "liabilities"
	case "equity":
		return "equity"
	}
	return ""
}

type combinedMigrationSection struct {
	Name   string `json:"name"`
	Bucket string `json:"bucket"`
	Lines  []int  `json:"lines"`
}

func init() {
	m.Register(func(app core.App) error {
		return migrateCombinedBalanceSheetSections(app, upgradeCombinedBalanceSheetSections)
	}, func(app core.App) error {
		return migrateCombinedBalanceSheetSections(app, downgradeCombinedBalanceSheetSections)
	})
}

func migrateCombinedBalanceSheetSections(app core.App, change func([]combinedMigrationLine, []combinedMigrationSection) []combinedMigrationSection) error {
	records, err := app.FindRecordsByFilter("report_groups", "", "id", 0, 0)
	if err != nil {
		return err
	}
	for _, record := range records {
		if record.GetString("settings") == "" {
			continue
		}
		var settings map[string]json.RawMessage
		if err := json.Unmarshal([]byte(record.GetString("settings")), &settings); err != nil {
			return fmt.Errorf("read combined report group %s: %w", record.Id, err)
		}
		if len(settings["sections"]) == 0 {
			continue
		}
		var sections map[string]json.RawMessage
		if err := json.Unmarshal(settings["sections"], &sections); err != nil {
			return fmt.Errorf("read combined report group %s sections: %w", record.Id, err)
		}
		if len(sections["balance-sheet"]) == 0 {
			continue
		}
		var balance []combinedMigrationSection
		if err := json.Unmarshal(sections["balance-sheet"], &balance); err != nil {
			return fmt.Errorf("read combined report group %s balance sheet sections: %w", record.Id, err)
		}
		var lines []combinedMigrationLine
		if err := json.Unmarshal(settings["lines"], &lines); err != nil {
			return fmt.Errorf("read combined report group %s lines: %w", record.Id, err)
		}
		updatedBalance, err := json.Marshal(change(lines, balance))
		if err != nil {
			return err
		}
		sections["balance-sheet"] = updatedBalance
		settings["sections"], err = json.Marshal(sections)
		if err != nil {
			return err
		}
		record.Set("settings", settings)
		if err := app.Save(record); err != nil {
			return err
		}
	}
	return nil
}

// UpgradeCombinedBalanceSheetSections preserves memberships from settings
// saved when a section could span the whole Assets or Liabilities category.
func upgradeCombinedBalanceSheetSections(lines []combinedMigrationLine, sections []combinedMigrationSection) []combinedMigrationSection {
	var upgraded []combinedMigrationSection
	for _, section := range sections {
		if !slices.Contains([]string{"assets", "liabilities", "equity"}, section.Bucket) {
			upgraded = append(upgraded, section)
			continue
		}
		indexes := map[string]int{}
		for _, i := range section.Lines {
			if i < 0 || i >= len(lines) {
				continue
			}
			line := lines[i]
			if migrationBalanceSheetBucket(line) != section.Bucket {
				continue
			}
			anchor := line.anchor()
			index, found := indexes[anchor]
			if !found {
				index = len(upgraded)
				indexes[anchor] = index
				upgraded = append(upgraded, combinedMigrationSection{Name: section.Name, Bucket: anchor})
			}
			upgraded[index].Lines = append(upgraded[index].Lines, i)
		}
		if len(indexes) == 0 {
			bucket := section.Bucket
			for _, line := range lines {
				if migrationBalanceSheetBucket(line) == bucket {
					section.Bucket = line.anchor()
					break
				}
			}
			switch section.Bucket {
			case "assets":
				section.Bucket = "asset"
			case "liabilities":
				section.Bucket = "liability"
			}
			section.Lines = []int{}
			upgraded = append(upgraded, section)
		}
	}
	return upgraded
}

func downgradeCombinedBalanceSheetSections(lines []combinedMigrationLine, sections []combinedMigrationSection) []combinedMigrationSection {
	for i, section := range sections {
		lineType := ""
		for _, line := range lines {
			if line.anchor() == section.Bucket {
				lineType = migrationBalanceSheetBucket(line)
				break
			}
		}
		switch section.Bucket {
		case "asset":
			lineType = "assets"
		case "liability":
			lineType = "liabilities"
		}
		if lineType != "" {
			sections[i].Bucket = lineType
		}
	}
	return sections
}
