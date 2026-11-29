package main

import (
	"errors"
	"fmt"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase"
	"github.com/compdani/lineledger/internal/access"
	"github.com/compdani/lineledger/internal/ledger"
	"github.com/spf13/cobra"
)

// registerDepreciationCLI adds Laravel's depreciation:generate command. Drafts
// are idempotent per asset-month, so running it twice never posts twice.
func registerDepreciationCLI(app *pocketbase.PocketBase, service *ledger.Service) {
	var company string
	command := &cobra.Command{
		Use:   "depreciation:generate",
		Short: "Generate monthly depreciation drafts for every active company",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			companies, err := app.FindRecordsByFilter("companies",
				"active = true && deleted_at = ''", "name", 0, 0, dbx.Params{})
			if err != nil {
				return err
			}
			principal := &access.Principal{Kind: access.ActorWorker, ActorID: "depreciation:generate"}
			generated := 0
			for _, record := range companies {
				if company != "" && record.Id != company && record.GetString("slug") != company {
					continue
				}
				if err := service.GenerateDepreciationDrafts(cmd.Context(), principal, record.Id, time.Now()); err != nil {
					return fmt.Errorf("company %s: %w", record.Id, err)
				}
				generated++
			}
			if company != "" && generated == 0 {
				return errors.New("company not found")
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "depreciation drafts generated for %d company(ies)\n", generated)
			return err
		},
	}
	command.Flags().StringVar(&company, "company", "", "company ID or slug (default: every active company)")
	app.RootCmd.AddCommand(command)
}
