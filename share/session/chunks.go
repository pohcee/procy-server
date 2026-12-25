// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

package session

import "sync"

// chunkSize is the unit of buffered bytes; an idle stream holds none.
const chunkSize = 16 << 10

var chunkPool = sync.Pool{New: func() any { b := make([]byte, chunkSize); return &b }}

// chunks is a FIFO of bytes in pooled chunks.
type chunks struct {
	c    []*[]byte
	head int // offset into c[0]
	tail int // bytes used in the last chunk
	n    int
}

func (q *chunks) Len() int { return q.n }

func (q *chunks) Append(p []byte) {
	for len(p) > 0 {
		if len(q.c) == 0 || q.tail == chunkSize {
			q.c = append(q.c, chunkPool.Get().(*[]byte))
			q.tail = 0
		}
		k := copy((*q.c[len(q.c)-1])[q.tail:], p)
		q.tail += k
		q.n += k
		p = p[k:]
	}
}

// Trim drops k bytes (at most Len) from the front.
func (q *chunks) Trim(k int) {
	k = min(k, q.n)
	q.n -= k
	for k > 0 {
		end := chunkSize
		if len(q.c) == 1 {
			end = q.tail
		}
		d := min(k, end-q.head)
		q.head += d
		k -= d
		if q.head == end {
			q.drop()
		}
	}
	if q.n == 0 {
		q.Reset()
	}
}

func (q *chunks) drop() {
	chunkPool.Put(q.c[0])
	q.c[0] = nil
	q.c = q.c[1:]
	q.head = 0
	if len(q.c) == 0 {
		q.c, q.tail = nil, 0
	}
}

// Peek returns up to n contiguous bytes at offset off (< Len) from the front.
func (q *chunks) Peek(off, n int) []byte {
	off += q.head
	i := off / chunkSize
	o := off % chunkSize
	end := chunkSize
	if i == len(q.c)-1 {
		end = q.tail
	}
	b := (*q.c[i])[o:end]
	if len(b) > n {
		b = b[:n]
	}
	return b
}

// ReadInto moves bytes from the front into p.
func (q *chunks) ReadInto(p []byte) int {
	n := 0
	for len(p) > 0 && q.n > 0 {
		k := copy(p, q.Peek(0, len(p)))
		q.Trim(k)
		p = p[k:]
		n += k
	}
	return n
}

func (q *chunks) Reset() {
	for _, b := range q.c {
		chunkPool.Put(b)
	}
	*q = chunks{}
}
