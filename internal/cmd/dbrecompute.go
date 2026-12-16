// Does:  Defines db recompute: rewrites each stored registrable domain from its stored name, a page of rows at a time.
// Holds: Each page is its own short write transaction, so a stopped run leaves whole pages and a second run finishes the rest.

package cmd

import (
	"fmt"

	"github.com/spf13/cobra"
)

var dbRecomputeCmd = &cobra.Command{
	Use:   "recompute",
	Short: "Recompute the stored registrable domain of every hit",
	Long: `Recompute each stored hit's registrable domain from its name with the
current public suffix rule, and write it where it differs. Nothing else in a
row changes. Safe beside a running watch: each page of 1000 rows is one short
write. A run that stops is simply run again.

Examples:
  ctsnare db recompute`,
	Args:         cobra.NoArgs,
	SilenceUsage: true,
	RunE:         runDBRecompute,
}

func init() {
	dbCmd.AddCommand(dbRecomputeCmd)
}

func runDBRecompute(cmd *cobra.Command, _ []string) error {
	store, err := openDB()
	if err != nil {
		return err
	}
	defer closeStore(store)

	ctx := cmd.Context()
	var changed int
	var after int64
	for {
		n, last, pageErr := store.RecomputeBaseDomains(ctx, after, rescorePageSize)
		if pageErr != nil {
			return fmt.Errorf("recomputing registrable domains after %d hits changed: %w", changed, pageErr)
		}
		if last == 0 {
			break
		}
		changed += n
		after = last
	}
	// Why: The page operation returns only the last row id it read, and row ids have gaps where hits were deleted.
	read, err := store.CountHitsThrough(ctx, after)
	if err != nil {
		return err
	}
	fmt.Printf("recomputed registrable domains: %d of %d hits changed\n", changed, read)
	return nil
}
