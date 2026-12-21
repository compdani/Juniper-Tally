package quickbooks

import "errors"

// Resource bounds for QuickBooks imports. Uploads are already size-capped by
// the web layer; these stop a well-formed but hostile file from making the
// parser hold millions of rows or a single gigantic record in memory.
const (
	// MaxCSVRows bounds the data rows read from a list or report CSV. It
	// matches ledger.QuickBooksChartMaxRows, the most any importer persists.
	MaxCSVRows = 65536
	// MaxIIFLineBytes bounds one IIF record (one physical line).
	MaxIIFLineBytes = 1 << 20
	// MaxTransactionLines bounds the distribution lines of one journal
	// transaction in an IIF or Journal CSV export.
	MaxTransactionLines = 10000
)

var (
	// ErrTooManyRows is returned when a CSV exceeds MaxCSVRows data rows.
	ErrTooManyRows = errors.New("quickbooks: file has too many rows")
	// ErrIIFLineTooLong is returned when an IIF line exceeds MaxIIFLineBytes.
	ErrIIFLineTooLong = errors.New("quickbooks: IIF line is too long")
	// ErrTooManyTransactionLines is returned when a transaction exceeds
	// MaxTransactionLines distribution lines.
	ErrTooManyTransactionLines = errors.New("quickbooks: transaction has too many lines")
)
