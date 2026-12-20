package portuse

import (
	"encoding/json"
)

// In a cluster, what a node counts is shipped through ingest_port_use (migration 2010): from a device process's
// outbox, or directly by a node with storage role "all" (both in package storage/postgres/device). Operators read
// it through rport_operator_port_use (package storage/postgres/portuse).

// Payload returns it as ingest_port_use takes it (one item of its batch).
func (it Item) Payload() ([]byte, error) {
	it.OpenedBy = validOpenedBy(it.OpenedBy)
	return json.Marshal(it)
}

// Batch returns items as a batch of ingest_port_use.
func Batch(items []Item) ([]byte, error) {
	batch := make([]json.RawMessage, len(items))
	for i, it := range items {
		p, err := it.Payload()
		if err != nil {
			return nil, err
		}
		batch[i] = p
	}
	return json.Marshal(batch)
}
