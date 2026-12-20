package chclient

import "os"

// keepKeyOwner does nothing on Windows: the key's DACL allows SYSTEM and Administrators, as the service.
func keepKeyOwner(string, os.FileInfo) {}
