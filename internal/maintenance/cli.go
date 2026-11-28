package maintenance

import (
	"errors"
	"fmt"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase"
	"github.com/compdani/lineledger/internal/ledger"
	"github.com/compdani/lineledger/internal/payroll"
	"github.com/spf13/cobra"
)

func RegisterCLI(app *pocketbase.PocketBase) {
	var date string
	command := &cobra.Command{
		Use:   "payroll:accrue-time-off [company]",
		Short: "Advance calendar-based time-off accrual balances",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if date != "" {
				if _, err := time.Parse(time.DateOnly, date); err != nil {
					return errors.New("--date must be a valid YYYY-MM-DD date")
				}
			}
			filter := "active = true && deleted_at = ''"
			params := dbx.Params{}
			if len(args) == 1 {
				filter += " && (id = {:company} || slug = {:company})"
				params["company"] = args[0]
			}
			companies, err := app.FindRecordsByFilter("companies", filter, "id", 0, 0, params)
			if err != nil {
				return err
			}
			if len(companies) == 0 {
				return errors.New("no matching active company")
			}
			var failures []error
			for _, company := range companies {
				at := time.Now()
				if date != "" {
					loc := time.UTC
					if zone := company.GetString("timezone"); zone != "" {
						loc, err = time.LoadLocation(zone)
						if err != nil {
							failures = append(failures, fmt.Errorf("%s: %w", company.GetString("slug"), err))
							continue
						}
					}
					at, _ = time.ParseInLocation(time.DateOnly, date, loc)
				}
				advanced, err := payroll.AdvanceTimeOff(cmd.Context(), app, company, at)
				if err != nil {
					failures = append(failures, fmt.Errorf("%s: %w", company.GetString("slug"), err))
					continue
				}
				fmt.Fprintf(cmd.OutOrStdout(), "%s: %d assignments accrued or rolled over\n", company.GetString("slug"), advanced)
			}
			return errors.Join(failures...)
		},
	}
	command.Flags().StringVar(&date, "date", "", "company-local date (YYYY-MM-DD)")
	app.RootCmd.AddCommand(command, newPayrollBackfillCommand(app))
}

func newPayrollBackfillCommand(app *pocketbase.PocketBase) *cobra.Command {
	return &cobra.Command{
		Use: "payroll:backfill-accounts [company]", Short: "Create missing payroll posting accounts",
		Args: cobra.MaximumNArgs(1), SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			filter := "deleted_at = ''"
			params := dbx.Params{}
			if len(args) == 1 {
				filter += " && (id = {:company} || slug = {:company})"
				params["company"] = args[0]
			}
			companies, err := app.FindRecordsByFilter("companies", filter, "id", 0, 0, params)
			if err != nil {
				return err
			}
			if len(companies) == 0 {
				return errors.New("no matching company")
			}
			for _, company := range companies {
				created, err := ledger.BackfillPayrollAccounts(cmd.Context(), app, company.Id)
				if err != nil {
					return err
				}
				fmt.Fprintf(cmd.OutOrStdout(), "%s: created %d payroll accounts\n", company.GetString("slug"), created)
			}
			return nil
		},
	}
}
