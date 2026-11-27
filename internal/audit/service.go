package audit

import (
	"context"

	"github.com/Juliemelich/persefona-api/internal/database"
)

// Logger is the contract services will depend on once audit events exist.
// Implementations must call Validate, sanitise Metadata and write the entry
// using the supplied Querier so it shares the caller's transaction.
//
// No implementation is provided in this phase because there is no audit
// table; adding one requires its own migration.
type Logger interface {
	LogEvent(ctx context.Context, q database.Querier, log AuditLog) (*AuditLog, error)
}
