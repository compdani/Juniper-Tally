package maintenance

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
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
	app.RootCmd.AddCommand(command, newPayrollCalculationCommand(), newPayrollConstantsCommand(), newPayrollBackfillCommand(app), newPayrollTemplatesCommand())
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
			if report.Cases == 0 || report.Awaiting != 0 || len(report.Failures) != 0 {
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

func newPayrollBackfillCommand(app *pocketbase.PocketBase) *cobra.Command {
	return &cobra.Command{
		Use: "payroll:backfill-accounts [company]", Short: "Create missing Canadian payroll chart accounts",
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
				if country := company.GetString("address_country"); country != "" && country != "CA" {
					continue
				}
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

//go:embed payroll_templates.py
var payrollTemplateVerifier string

//go:embed payroll_template_maps.json
var payrollTemplateMaps []byte

func newPayrollTemplatesCommand() *cobra.Command {
	var templateDir, customDir string
	cmd := &cobra.Command{
		Use: "payroll:verify-slip-templates [year]", Short: "Render marker values on the installed payroll slip templates",
		Args: cobra.MaximumNArgs(1), SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			year := time.Now().Year()
			years := []string{strconv.Itoa(year - 1), strconv.Itoa(year)}
			if len(args) == 1 {
				if value, err := strconv.Atoi(args[0]); err != nil || value < 1900 || value > 9999 {
					return errors.New("invalid payroll tax year")
				}
				years = args
			}
			pythonArgs := append([]string{"-c", payrollTemplateVerifier, templateDir, customDir}, years...)
			verify := exec.CommandContext(cmd.Context(), "python3", pythonArgs...)
			verify.Stdin = bytes.NewReader(payrollTemplateMaps)
			verify.Stdout, verify.Stderr = cmd.OutOrStdout(), cmd.ErrOrStderr()
			if err := verify.Run(); err != nil {
				return fmt.Errorf("payroll slip template verification requires Python 3 and PyMuPDF: %w", err)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&templateDir, "template-dir", "resources/pdf-templates/slips", "shipped slip template directory")
	cmd.Flags().StringVar(&customDir, "custom-template-dir", "storage/app/slip-templates", "deployment slip template directory")
	return cmd
}
