package maintenance

import (
	"errors"
	"fmt"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase"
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
	app.RootCmd.AddCommand(command, newPayrollCalculationCommand(), newPayrollConstantsCommand())
}

func newPayrollCalculationCommand() *cobra.Command {
	return &cobra.Command{
		Use: "payroll:verify-calculations", Short: "Verify the payroll engine against the exact-cent reference matrix", Args: cobra.NoArgs, SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			report, err := payroll.VerifyCalculations()
			if err != nil {
				return err
			}
			for _, failure := range report.Failures {
				fmt.Fprintln(cmd.OutOrStdout(), failure)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%d cases, %d matched amounts, %d components awaiting a reference\n", report.Cases, report.Matched, report.Awaiting)
			if report.Cases == 0 || len(report.Failures) != 0 {
				return errors.New("payroll calculation verification failed")
			}
			return nil
		},
	}
}

func newPayrollConstantsCommand() *cobra.Command {
	return &cobra.Command{
		Use: "payroll:verify-constants", Short: "Verify contribution ceilings in the loaded payroll tables", Args: cobra.NoArgs, SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			checked, failures, err := payroll.VerifyConstants()
			if err != nil {
				return err
			}
			for _, failure := range failures {
				fmt.Fprintln(cmd.OutOrStdout(), failure)
			}
			if checked == 0 || len(failures) != 0 {
				return errors.New("payroll constants verification failed")
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%d contribution maxima verified\n", checked)
			return nil
		},
	}
}
