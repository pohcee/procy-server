package connect

import (
	"sync"

	"github.com/pohcee/procy-server/share/tenant"
)

// Limits bounds the open connections of one user and of one organization in this process.
type Limits struct {
	perUser, perOrg int
	mu              sync.Mutex
	users           map[userKey]int
	orgs            map[tenant.ID]int
}

type userKey struct {
	tenant tenant.ID
	user   string
}

// NewLimits returns limits of perUser connections per user and perOrg per organization; 0: no limit.
func NewLimits(perUser, perOrg int) *Limits {
	return &Limits{perUser: perUser, perOrg: perOrg, users: map[userKey]int{}, orgs: map[tenant.ID]int{}}
}

// acquire takes a slot of user in tid; ok false: one of the limits is reached. release frees it.
func (l *Limits) acquire(tid tenant.ID, user string) (release func(), ok bool) {
	if l == nil {
		return func() {}, true
	}
	k := userKey{tid, user}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.perUser > 0 && l.users[k] >= l.perUser || l.perOrg > 0 && l.orgs[tid] >= l.perOrg {
		return nil, false
	}
	l.users[k]++
	l.orgs[tid]++
	var once sync.Once
	return func() {
		once.Do(func() {
			l.mu.Lock()
			defer l.mu.Unlock()
			if l.users[k]--; l.users[k] == 0 {
				delete(l.users, k)
			}
			if l.orgs[tid]--; l.orgs[tid] == 0 {
				delete(l.orgs, tid)
			}
		})
	}, true
}

// open is how many connections user has open in tid.
func (l *Limits) open(tid tenant.ID, user string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.users[userKey{tid, user}]
}
