package recordings

// Abandon stops the recorder without storing anything more, as if its server had died.
func (r *Recorder) Abandon() {
	r.closeOnce.Do(func() {
		close(r.stop)
		<-r.loopDone
		r.mu.Lock()
		defer r.mu.Unlock()
		r.closed = true
		r.waitLocked()
	})
}
