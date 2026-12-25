package procystorage

// SetDeleteCheckEvery makes DeleteAll check every n objects; the returned func restores it.
func SetDeleteCheckEvery(n int) func() {
	old := deleteCheckEvery
	deleteCheckEvery = n
	return func() { deleteCheckEvery = old }
}
