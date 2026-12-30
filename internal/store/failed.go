package store

import (
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Failed reports an error of the database itself: it refused a statement, it
// could not be reached, or its tables do not match. It looks at the type and
// never at the words, because any other error can speak of a session or of SQL.
func Failed(err error) bool {
	var refused *pgconn.PgError
	var unreachable *pgconn.ConnectError
	var parse *pgconn.ParseConfigError
	var schema *SchemaError
	return errors.As(err, &refused) || errors.As(err, &unreachable) || errors.As(err, &parse) || errors.As(err, &schema) ||
		errors.Is(err, pgx.ErrTxClosed) || errors.Is(err, pgx.ErrTxCommitRollback)
}
