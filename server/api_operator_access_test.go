package chserver

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/pohcee/procy-server/server/operatoraccess"
	"github.com/pohcee/procy-server/share/logger"
)

type marksBackend struct {
	marks map[string]operatoraccess.Mark
	err   error
}

func (b marksBackend) Claim(context.Context, int, time.Duration) ([]operatoraccess.Notice, error) {
	return nil, nil
}
func (b marksBackend) Audit(context.Context, int64, string) (bool, error) { return false, nil }
func (b marksBackend) Set(context.Context, int64, operatoraccess.Update) error {
	return nil
}
func (b marksBackend) Summarize(context.Context, operatoraccess.Notice, time.Time) ([]operatoraccess.Notice, error) {
	return nil, nil
}
func (b marksBackend) Gather(context.Context, operatoraccess.Notice, []operatoraccess.Notice) ([]operatoraccess.Notice, error) {
	return nil, nil
}
func (b marksBackend) Exported(context.Context, string, string, string) ([]string, error) {
	return nil, b.err
}
func (b marksBackend) ActingOperator(ctx context.Context, _ string) (context.Context, error) {
	return ctx, b.err
}
func (b marksBackend) Marks(context.Context, []string) (map[string]operatoraccess.Mark, error) {
	return b.marks, b.err
}

// The member list never fails for the operator marks: a failed lookup leaves them out.
func TestOperatorMarksNeverFailTheMemberList(t *testing.T) {
	al := &APIListener{Logger: logger.NewLogger("test", logger.LogOutput{}, logger.LogLevelError)}
	assert.Nil(t, al.operatorMarks(context.Background(), []string{"a"}), "standalone: none")

	al.operatorAccess = &operatorAccess{backend: marksBackend{marks: map[string]operatoraccess.Mark{"a": {Operator: true}}}}
	assert.Equal(t, map[string]operatoraccess.Mark{"a": {Operator: true}}, al.operatorMarks(context.Background(), []string{"a"}))

	al.operatorAccess = &operatorAccess{backend: marksBackend{err: errors.New("database down")}}
	assert.Nil(t, al.operatorMarks(context.Background(), []string{"a"}))
}

// P4: when it can't be told whether the user changing members is a platform operator, the change isn't made.
func TestOperatorActingFailsClosed(t *testing.T) {
	al := &APIListener{Logger: logger.NewLogger("test", logger.LogOutput{}, logger.LogLevelError),
		operatorAccess: &operatorAccess{backend: marksBackend{err: errors.New("db down")}}}
	called := false
	h := al.wrapOperatorActing(func(http.ResponseWriter, *http.Request) { called = true })
	w := httptest.NewRecorder()
	h(w, httptest.NewRequest(http.MethodDelete, "/users/alice", nil))
	assert.False(t, called)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}
