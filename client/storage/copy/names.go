package copy

import (
	"errors"
	"strings"
	"unicode/utf8"
)

// MaxObjectName is Google's limit for an object name, in bytes.
const MaxObjectName = 1024

// Reasons why a name is skipped. They are shown in the copy's errors.
var (
	errNameWindows  = errors.New("Windows can't hold this name (it has one of \\ / : * ? \" < > |, ends in a dot or space, or is reserved like CON or NUL)")
	errNameNUL      = errors.New("the name has a NUL character or a slash")
	errNameParts    = errors.New("the bucket name has an empty, \".\" or \"..\" folder (\"//\", \"/./\")")
	errNameLong     = errors.New("the bucket name would be longer than 1024 bytes")
	errNameEncoding = errors.New("the name isn't valid UTF-8 or has a line break, which bucket names can't have")
)

// checkLocalName reports whether a device file system can hold the name (one path part). windows applies the rules of
// Windows and SMB shares; the others apply everywhere.
func checkLocalName(name string, windows bool) error {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\x00") {
		return errNameNUL
	}
	if !windows {
		return nil
	}
	if strings.ContainsFunc(name, func(r rune) bool { return r < ' ' || strings.ContainsRune(`\:*?"<>|`, r) }) ||
		strings.HasSuffix(name, ".") || strings.HasSuffix(name, " ") || reservedWindows(name) {
		return errNameWindows
	}
	return nil
}

// reservedWindows reports device names, which Windows takes as such also with an extension ("nul.txt").
func reservedWindows(name string) bool {
	base, _, _ := strings.Cut(name, ".")
	base = strings.ToUpper(strings.TrimRight(base, " "))
	switch base {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		return true
	}
	if len(base) >= 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) {
		switch base[3:] {
		case "0", "1", "2", "3", "4", "5", "6", "7", "8", "9", "¹", "²", "³":
			return true
		}
	}
	return false
}

// checkLocalPath checks every part of a slash path (files: "a/b.txt", folders: "a/b/").
func checkLocalPath(p string, windows bool) error {
	for part := range strings.SplitSeq(strings.TrimSuffix(p, "/"), "/") {
		if err := checkLocalName(part, windows); err != nil {
			return err
		}
	}
	return nil
}

// checkObjectPath checks a path relative to the copy's prefix as part of an object name, whichever side it comes from.
// prefixLen is the length of the full prefix in front of it.
func checkObjectPath(p string, prefixLen int) error {
	if !utf8.ValidString(p) || strings.ContainsAny(p, "\r\n\x00") {
		return errNameEncoding
	}
	if prefixLen+len(p) > MaxObjectName {
		return errNameLong
	}
	for part := range strings.SplitSeq(strings.TrimSuffix(p, "/"), "/") {
		if part == "" || part == "." || part == ".." {
			return errNameParts
		}
	}
	return nil
}
