package smb2

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"

	"github.com/cloudsoda/go-smb2/internal/smb2"
)

const fsctlValidateNegotiateInfo = 0x00140204

// negotiated is what client and server have told each other first, when nothing could be signed yet. See MS-SMB2
// 2.2.31.4 and 2.2.32.6 for its form.
type negotiated struct {
	request  []byte
	response []byte
}

func newNegotiated(req *smb2.NegotiateRequest, r smb2.NegotiateResponseDecoder) negotiated {
	le := binary.LittleEndian
	var n negotiated
	n.request = le.AppendUint32(n.request, req.Capabilities)
	n.request = append(n.request, req.ClientGuid[:]...)
	n.request = le.AppendUint16(n.request, uint16(req.SecurityMode))
	n.request = le.AppendUint16(n.request, uint16(len(req.Dialects)))
	for _, d := range req.Dialects {
		n.request = le.AppendUint16(n.request, d)
	}
	n.response = le.AppendUint32(n.response, r.Capabilities())
	n.response = append(n.response, r.ServerGuid()...)
	n.response = le.AppendUint16(n.response, r.SecurityMode())
	n.response = le.AppendUint16(n.response, r.DialectRevision())
	return n
}

type rawBytes []byte

func (b rawBytes) Size() int       { return len(b) }
func (b rawBytes) Encode(p []byte) { copy(p, b) }

// validateNegotiate asks the server, now signed, whether it was told what we said first, and has answered what we got.
// Otherwise somebody in the middle could make both sides believe that the other one can't encrypt. SMB 3.1.1 doesn't need
// this, as its keys are made from those first messages. The question works in any share (MS-SMB2 3.2.5.5).
func (tc *treeConn) validateNegotiate(ctx context.Context) error {
	if tc.dialect == smb2.SMB311 || !tc.requireSigning {
		return nil
	}
	req := &smb2.IoctlRequest{
		CtlCode:           fsctlValidateNegotiateInfo,
		FileId:            sentinelFileId,
		MaxOutputResponse: uint32(len(tc.negotiated.response)),
		Flags:             smb2.SMB2_0_IOCTL_IS_FSCTL,
		Input:             rawBytes(tc.negotiated.request),
	}
	var err error
	if req.CreditCharge, _, err = tc.borrowCredits(ctx, 0); err != nil {
		return err
	}
	res, err := tc.sendRecv(ctx, smb2.SMB2_IOCTL, req)
	var status *ResponseError
	switch {
	case err == nil:
	case errors.As(err, &status), errors.Is(err, os.ErrNotExist):
		return nil // an old server that doesn't know the question. Its answer is signed, so it wasn't put there.
	case errors.Is(err, os.ErrPermission):
		return fmt.Errorf("%w: it has refused what was negotiated", ErrInsecure)
	default:
		return err
	}
	if r := smb2.IoctlResponseDecoder(res); r.IsInvalid() || !bytes.Equal(r.Output(), tc.negotiated.response) {
		return fmt.Errorf("%w: what was negotiated has been changed on the way", ErrInsecure)
	}
	return nil
}
