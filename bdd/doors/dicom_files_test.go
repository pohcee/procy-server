//nolint:gosec // sizes of the test's own small files, always in range
package doors_test

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// Made-up DICOM files for TestDicom: explicit VR little endian, with the pixel data last and no real person in them.

const (
	ctImageStorage        = "1.2.840.10008.5.1.4.1.1.2"
	multiframeByteStorage = "1.2.840.10008.5.1.4.1.1.7.2"
	explicitLittleEndian  = "1.2.840.10008.1.2.1"
	testUIDRoot           = "1.2.826.0.1.3680043.2.1143.99" // the files never leave the test
)

// image is one made-up DICOM file.
type image struct {
	sopClass, study  string
	instance         int
	rows, cols, bits int
	frames           int
}

func (i image) pixelBytes() int64 {
	return int64(i.rows) * int64(i.cols) * int64(i.bits/8) * int64(i.frames)
}

// element writes one data element with a short value, padded to an even length.
func element(b *bytes.Buffer, group, elem uint16, vr string, value any) {
	var v []byte
	switch x := value.(type) {
	case string:
		v = []byte(x)
		if len(v)%2 == 1 {
			pad := byte(' ')
			if vr == "UI" {
				pad = 0
			}
			v = append(v, pad)
		}
	case uint16:
		v = binary.LittleEndian.AppendUint16(nil, x)
	case uint32:
		v = binary.LittleEndian.AppendUint32(nil, x)
	case []byte:
		v = x
	}
	b.Write(binary.LittleEndian.AppendUint16(binary.LittleEndian.AppendUint16(nil, group), elem))
	b.WriteString(vr)
	if vr == "OB" || vr == "OW" {
		b.Write([]byte{0, 0})
		b.Write(binary.LittleEndian.AppendUint32(nil, uint32(len(v))))
	} else {
		b.Write(binary.LittleEndian.AppendUint16(nil, uint16(len(v))))
	}
	b.Write(v)
}

// write writes the file and returns the SHA-256 of its pixel data.
func (i image) write(t *testing.T, path string) string {
	t.Helper()
	sop := fmt.Sprintf("%s.%d", i.study, i.instance)
	var meta bytes.Buffer
	element(&meta, 0x0002, 0x0001, "OB", []byte{0, 1})
	element(&meta, 0x0002, 0x0002, "UI", i.sopClass)
	element(&meta, 0x0002, 0x0003, "UI", sop)
	element(&meta, 0x0002, 0x0010, "UI", explicitLittleEndian)
	element(&meta, 0x0002, 0x0012, "UI", testUIDRoot)

	var h bytes.Buffer
	h.Write(make([]byte, 128))
	h.WriteString("DICM")
	element(&h, 0x0002, 0x0000, "UL", uint32(meta.Len()))
	h.Write(meta.Bytes())
	element(&h, 0x0008, 0x0016, "UI", i.sopClass)
	element(&h, 0x0008, 0x0018, "UI", sop)
	element(&h, 0x0008, 0x0020, "DA", "20260101")
	element(&h, 0x0008, 0x0030, "TM", "120000")
	element(&h, 0x0008, 0x0050, "SH", "TEST1")
	element(&h, 0x0008, 0x0060, "CS", "CT")
	element(&h, 0x0010, 0x0010, "PN", marker)
	element(&h, 0x0010, 0x0020, "LO", "TEST-0001")
	element(&h, 0x0020, 0x000d, "UI", i.study)
	element(&h, 0x0020, 0x000e, "UI", i.study+".0")
	element(&h, 0x0020, 0x0010, "SH", "1")
	element(&h, 0x0020, 0x0013, "IS", fmt.Sprint(i.instance))
	element(&h, 0x0028, 0x0002, "US", uint16(1))
	element(&h, 0x0028, 0x0004, "CS", "MONOCHROME2")
	if i.frames > 1 {
		element(&h, 0x0028, 0x0008, "IS", fmt.Sprint(i.frames))
	}
	element(&h, 0x0028, 0x0010, "US", uint16(i.rows))
	element(&h, 0x0028, 0x0011, "US", uint16(i.cols))
	element(&h, 0x0028, 0x0100, "US", uint16(i.bits))
	element(&h, 0x0028, 0x0101, "US", uint16(i.bits))
	element(&h, 0x0028, 0x0102, "US", uint16(i.bits-1))
	element(&h, 0x0028, 0x0103, "US", uint16(0))
	h.Write([]byte{0xe0, 0x7f, 0x10, 0x00, 'O', 'W', 0, 0})
	h.Write(binary.LittleEndian.AppendUint32(nil, uint32(i.pixelBytes())))

	f, err := os.Create(path)
	require.NoError(t, err)
	defer f.Close()
	w := bufio.NewWriterSize(f, 1<<20)
	_, err = w.Write(h.Bytes())
	require.NoError(t, err)
	sum := sha256.New()
	noise := rand.New(rand.NewSource(int64(i.instance))) //nolint:gosec // test data, nothing secret
	_, err = io.CopyN(io.MultiWriter(w, sum), noise, i.pixelBytes())
	require.NoError(t, err)
	require.NoError(t, w.Flush())
	return hex.EncodeToString(sum.Sum(nil))
}

// pixelSums is the SHA-256 of the pixel data of each DICOM file in dir, with how often it is there.
func pixelSums(t *testing.T, dir string) map[string]int {
	t.Helper()
	sums := map[string]int{}
	require.NoError(t, filepath.WalkDir(dir, func(path string, e os.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		if sum, ok := pixelSum(t, path); ok {
			sums[sum]++
		}
		return nil
	}))
	return sums
}

// pixelSum is false for a file that isn't DICOM (the archive's index).
func pixelSum(t *testing.T, path string) (string, bool) {
	t.Helper()
	f, err := os.Open(path)
	require.NoError(t, err)
	defer f.Close()
	head := make([]byte, 4096)
	n, err := io.ReadFull(f, head)
	if n < 132 || string(head[128:132]) != "DICM" {
		return "", false
	}
	if err != nil {
		require.ErrorIs(t, err, io.ErrUnexpectedEOF)
	}
	at := bytes.Index(head[:n], []byte{0xe0, 0x7f, 0x10, 0x00, 'O', 'W', 0, 0})
	require.Positive(t, at, "%s: no pixel data in explicit VR little endian", path)
	size := int64(binary.LittleEndian.Uint32(head[at+8:]))
	_, err = f.Seek(int64(at+12), io.SeekStart)
	require.NoError(t, err)
	sum := sha256.New()
	_, err = io.CopyN(sum, f, size)
	require.NoError(t, err, "%s is cut short", path)
	return hex.EncodeToString(sum.Sum(nil)), true
}
