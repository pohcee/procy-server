package doors

import (
	"context"

	sharedoors "github.com/pohcee/procy-server/share/doors"
)

// EntryState is what only the nodes holding a door's entry clients know of the door.
type EntryState struct {
	// Reply is the first entry's last answer to put_doors for the door; nil: none yet. A node before failover
	// between exits answers only this, for the door's first entry.
	Reply *sharedoors.Status `json:"reply,omitempty"`
	// Open is how many connections the door has (on the node that answered).
	Open int `json:"open"`
	// Entries is what the node knows by each entry client it holds; nil from a node before failover.
	Entries map[string]EntryReply `json:"entries,omitempty"`
}

// ByEntry is s by entry client: Entries, or Reply and Open as first's (the door's first entry) from an older node.
func (s EntryState) ByEntry(first string) map[string]EntryReply {
	if s.Entries != nil {
		return s.Entries
	}
	return map[string]EntryReply{first: {Reply: s.Reply, Open: s.Open}}
}

// Cluster is how the API's doors service reaches the nodes of a cluster (server/peer). The tenant comes from ctx.
// nil in ServiceOptions: one server, whose own Service knows everything.
type Cluster interface {
	// Changed tells every live device node that door doorID was changed or deleted; each reads it again, not from its
	// cache, syncs the entry client it holds and ends the connections the door no longer allows. It tells all nodes,
	// not just the entry's: a door that was moved to another entry has connections on the old one's node. A node that
	// can't be reached or is too old is logged only: the check every RecheckEvery and the cache's age catch it.
	Changed(ctx context.Context, doorID string)
	// EntryStates asks the nodes holding the entry clients of list, each node once, and returns what they answered by
	// door ID, merged over the nodes of a door's entries. A door whose nodes didn't answer within StateWait is missing
	// from the result.
	EntryStates(ctx context.Context, list []Door) map[string]EntryState
}
