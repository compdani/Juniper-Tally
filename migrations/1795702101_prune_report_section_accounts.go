package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		_, err := app.DB().NewQuery(`
CREATE TRIGGER prune_report_section_accounts
AFTER UPDATE OF type, subtype, cash_flow_activity ON accounts
WHEN OLD.type IS NOT NEW.type OR OLD.subtype IS NOT NEW.subtype
	OR OLD.cash_flow_activity IS NOT NEW.cash_flow_activity
BEGIN
	UPDATE report_sections
	SET settings = (
		SELECT json_group_array(json(CASE
			WHEN json_extract(section.value, '$.group_key') IS NOT
				CASE report_sections.statement
					WHEN 'balance-sheet' THEN CASE WHEN NEW.type IN ('asset', 'liability', 'equity') THEN NEW.subtype END
					WHEN 'income-statement' THEN CASE
						WHEN NEW.subtype IN ('cost_of_goods_sold', 'cogs') THEN 'cogs'
						WHEN NEW.type IN ('income', 'expense') THEN NEW.type END
					WHEN 'cash-flow' THEN CASE
						WHEN NEW.subtype = 'bank' OR NEW.type IN ('income', 'expense') THEN NULL
						WHEN NEW.cash_flow_activity IN ('operating', 'investing', 'financing') THEN NEW.cash_flow_activity
						WHEN NEW.subtype IN ('fixed_asset', 'other_asset') THEN 'investing'
						WHEN NEW.subtype IN ('long_term_liability', 'other_liability', 'equity', 'retained_earnings',
							'unrestricted_net_assets', 'restricted_net_assets', 'endowment_net_assets') THEN 'financing'
						WHEN NEW.type = 'equity' THEN 'financing'
						WHEN NEW.type IN ('asset', 'liability') THEN 'operating' END
				END
				AND EXISTS (SELECT 1 FROM json_each(section.value, '$.accounts') WHERE value = NEW.public_id)
			THEN json_set(section.value, '$.accounts', json((
				SELECT json_group_array(value) FROM json_each(section.value, '$.accounts') WHERE value IS NOT NEW.public_id
			)))
			ELSE section.value END))
		FROM json_each(report_sections.settings) section
	)
	WHERE company = NEW.company AND EXISTS (
		SELECT 1 FROM json_each(report_sections.settings) section, json_each(section.value, '$.accounts') member
		WHERE member.value = NEW.public_id
	);
END;`).Execute()
		return err
	}, func(app core.App) error {
		_, err := app.DB().NewQuery("DROP TRIGGER IF EXISTS prune_report_section_accounts").Execute()
		return err
	})
}
