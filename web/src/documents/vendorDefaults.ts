// Puts the vendor's usual expense account on lines that have no account yet.
// An account the form doesn't offer (inactive, for example) is skipped.
export function fillDefaultExpenseAccount<T extends { account_id: number | null }>(
  lines: T[],
  accountID: number | undefined,
  accounts: { id: number }[],
  filled?: (line: T) => void,
): void {
  if (!accountID || !accounts.some((account) => account.id === accountID)) return
  for (const line of lines) {
    if (line.account_id) continue
    line.account_id = accountID
    filled?.(line)
  }
}
