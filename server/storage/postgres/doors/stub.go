package doors

import (
	"context"

	"github.com/jmoiron/sqlx"

	"github.com/pohcee/procy-server/server/doors"
)

type store struct {
	db           *sqlx.DB
	maxPerClient int
}

func (s *store) List(context.Context) ([]doors.Door, error) { return nil, errNotBuilt }
func (s *store) ListByClient(context.Context, string) ([]doors.Door, error) {
	return nil, errNotBuilt
}
func (s *store) Get(context.Context, string) (*doors.Door, error)  { return nil, errNotBuilt }
func (s *store) Insert(context.Context, *doors.Door) error         { return errNotBuilt }
func (s *store) Update(context.Context, *doors.Door) (bool, error) { return false, errNotBuilt }
func (s *store) Delete(context.Context, string) (bool, error)      { return false, errNotBuilt }
