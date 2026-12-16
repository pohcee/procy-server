package smbtest

import (
	"encoding/binary"

	"github.com/cloudsoda/go-smb2/internal/smb2"
	"github.com/cloudsoda/go-smb2/internal/utf16le"
)

// Attributes of files.
const (
	AttributeDirectory    = smb2.FILE_ATTRIBUTE_DIRECTORY
	AttributeReparsePoint = smb2.FILE_ATTRIBUTE_REPARSE_POINT
	TagSymlink            = smb2.IO_REPARSE_TAG_SYMLINK
)

// Opened returns the answer to a Create.
func Opened(attributes uint32, size int64) []byte {
	none := &smb2.Filetime{}
	return Encode(&smb2.CreateResponse{CreationTime: none, LastAccessTime: none, LastWriteTime: smb2.NsecToFiletime(0), ChangeTime: none,
		FileId: &smb2.FileId{Persistent: [8]byte{1}}, FileAttributes: attributes, EndofFile: size})
}

// Closed returns the answer to a Close.
func Closed() []byte {
	none := &smb2.Filetime{}
	return Encode(&smb2.CloseResponse{CreationTime: none, LastAccessTime: none, LastWriteTime: none, ChangeTime: none})
}

// Listed is an entry of a folder.
type Listed struct {
	Name       string
	Attributes uint32
	Tag        uint32 // if it is a reparse point
}

// List returns the answer to a QueryDirectory.
func List(entries ...Listed) []byte {
	var b []byte
	for i, e := range entries {
		name := utf16le.Encode(e.Name, utf16le.MapCharsNone)
		entry := make([]byte, 104, 104+len(name))
		le := binary.LittleEndian
		le.PutUint32(entry[56:], e.Attributes)
		le.PutUint32(entry[60:], uint32(len(name)))
		le.PutUint32(entry[64:], e.Tag)
		entry = append(entry, name...)
		if i < len(entries)-1 {
			entry = append(entry, make([]byte, -len(entry)&7)...)
			le.PutUint32(entry, uint32(len(entry)))
		}
		b = append(b, entry...)
	}
	return Encode(&smb2.QueryDirectoryResponse{Output: Bytes(b)})
}

// Name returns the path that a Create is about.
func (r Request) Name() string {
	req := smb2.CreateRequestDecoder(r.Packet[64:])
	return utf16le.Decode(r.Packet[req.NameOffset():][:req.NameLength()], utf16le.MapCharsNone)
}
