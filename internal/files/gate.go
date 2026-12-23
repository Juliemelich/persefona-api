package files

import "context"

// uploadGate limits concurrent uploads. Unlike the image processing gate of
// internal/images (one slot, CPU-bound), PDF uploads are network and disk
// bound and must not block photo processing, so they have their own gate.
type uploadGate struct {
	slots chan struct{}
}

func newUploadGate(slots int) *uploadGate {
	return &uploadGate{slots: make(chan struct{}, slots)}
}

// acquire waits for a free slot or until ctx is done, so a cancelled request
// leaves the queue. The returned release must be called exactly once.
func (g *uploadGate) acquire(ctx context.Context) (func(), error) {
	select {
	case g.slots <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		<-g.slots
		return nil, err
	}
	return func() { <-g.slots }, nil
}

// PDFUploadSlots is the number of PDF uploads handled at once; at most this
// many temporary files of up to MaxPDFBytes exist on disk.
const PDFUploadSlots = 2

var pdfUploadGate = newUploadGate(PDFUploadSlots)

// AcquirePDFUploadSlot takes one of the PDFUploadSlots slots before the
// upload body is read. It returns ctx.Err() when ctx ends while waiting.
func AcquirePDFUploadSlot(ctx context.Context) (func(), error) {
	return pdfUploadGate.acquire(ctx)
}
