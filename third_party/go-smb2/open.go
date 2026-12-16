package smb2

import (
	"os"
	"time"

	"github.com/cloudsoda/go-smb2/internal/smb2"
)

// Rights to ask for when opening something. A right that isn't needed can make the server refuse.
const (
	AccessRead            = smb2.FILE_READ_DATA // also: list a folder
	AccessWrite           = smb2.FILE_WRITE_DATA
	AccessReadAttributes  = smb2.FILE_READ_ATTRIBUTES
	AccessWriteAttributes = smb2.FILE_WRITE_ATTRIBUTES
	AccessDelete          = smb2.DELETE // also: rename
)

// What others may do with a file while it is open. The server refuses to open a file if somebody else's rights or
// sharing don't fit, with STATUS_SHARING_VIOLATION.
const (
	ShareRead   = smb2.FILE_SHARE_READ
	ShareWrite  = smb2.FILE_SHARE_WRITE
	ShareDelete = smb2.FILE_SHARE_DELETE
	ShareAll    = ShareRead | ShareWrite | ShareDelete
)

// Attributes of files.
const (
	AttributeReadOnly = smb2.FILE_ATTRIBUTE_READONLY
	AttributeHidden   = smb2.FILE_ATTRIBUTE_HIDDEN
	AttributeArchive  = smb2.FILE_ATTRIBUTE_ARCHIVE
)

// OpenOptions say how OpenWith opens something.
type OpenOptions struct {
	Access     uint32
	Share      uint32 // 0: nobody else may open it
	Attributes uint32 // of a new file
	Create     bool   // a new file or folder; that there is something already is an error
	File       bool   // folders are an error
	Folder     bool   // files are an error
	NoFollow   bool   // opens a link itself
}

// OpenWith opens or creates a file or folder. Unlike OpenFile, it can keep others out, and never changes an existing file.
func (fs *Share) OpenWith(name string, o OpenOptions) (*File, error) {
	name = normPath(name)
	if err := validatePath("open", name, false); err != nil {
		return nil, err
	}
	req := &smb2.CreateRequest{
		RequestedOplockLevel: smb2.SMB2_OPLOCK_LEVEL_NONE,
		ImpersonationLevel:   smb2.Impersonation,
		DesiredAccess:        o.Access,
		FileAttributes:       o.Attributes,
		ShareAccess:          o.Share,
		CreateDisposition:    smb2.FILE_OPEN,
		Mapping:              fs.mapping,
	}
	if o.Create {
		req.CreateDisposition = smb2.FILE_CREATE
	}
	if o.File {
		req.CreateOptions |= smb2.FILE_NON_DIRECTORY_FILE
	}
	if o.Folder {
		req.CreateOptions |= smb2.FILE_DIRECTORY_FILE
	}
	if o.NoFollow {
		req.CreateOptions |= smb2.FILE_OPEN_REPARSE_POINT
	}
	f, err := fs.createFile(name, req, !o.NoFollow)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: name, Err: err}
	}
	return f, nil
}

// Opened returns what the file was like when it was opened, without asking the server.
func (f *File) Opened() *FileStat { return f.fileStat }

// Rename moves the open file, which needs AccessDelete. newpath is relative to the share. With replace, a file that is
// there is replaced; otherwise that is an error.
func (f *File) Rename(newpath string, replace bool) error {
	newpath = normPath(newpath)
	if err := validatePath("rename to", newpath, false); err != nil {
		return err
	}
	info := &smb2.FileRenameInformationType2Encoder{FileName: newpath, Mapping: f.fs.mapping}
	if replace {
		info.ReplaceIfExists = 1
	}
	if err := f.setInfo(&smb2.SetInfoRequest{FileInfoClass: smb2.FileRenameInformation, Input: info}); err != nil {
		return &os.LinkError{Op: "rename", Old: f.name, New: newpath, Err: err}
	}
	return nil
}

// DeleteOnClose says whether the file is deleted when it is closed, also if that is because the connection breaks. It needs
// AccessDelete.
func (f *File) DeleteOnClose(on bool) error {
	info := &smb2.FileDispositionInformationEncoder{}
	if on {
		info.DeletePending = 1
	}
	if err := f.setInfo(&smb2.SetInfoRequest{FileInfoClass: smb2.FileDispositionInformation, Input: info}); err != nil {
		return &os.PathError{Op: "delete", Path: f.name, Err: err}
	}
	return nil
}

// SetTime sets the time of the last change, which then stays as it is, whatever is written through f. It also sets the
// attributes unless they are 0. It needs AccessWriteAttributes.
func (f *File) SetTime(mtime time.Time, attributes uint32) error {
	info := &smb2.FileBasicInformationEncoder{LastWriteTime: smb2.NsecToFiletime(mtime.UnixNano()), FileAttributes: attributes}
	if err := f.setInfo(&smb2.SetInfoRequest{FileInfoClass: smb2.FileBasicInformation, Input: info}); err != nil {
		return &os.PathError{Op: "chtimes", Path: f.name, Err: err}
	}
	return nil
}

// IsDisk reports whether the share has files, and isn't a printer or a pipe (IPC$).
func (fs *Share) IsDisk() bool { return fs.shareType == smb2.SMB2_SHARE_TYPE_DISK }
