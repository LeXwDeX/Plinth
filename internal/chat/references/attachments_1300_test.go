package references

import (
	"context"
	"errors"
	"io"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// recordInputs1300 answers the record of owner-a's upload and fails every read of its bytes.
type recordInputs1300 struct{ InputGateway }

func (recordInputs1300) OwnedInputAsset(_ context.Context, owner generation.OwnerID, id generation.AssetID) (generation.InputAsset, error) {
	if owner != "owner-a" || id != "upload-a" {
		return generation.InputAsset{}, &generation.Error{Code: generation.ErrNotFound}
	}
	return generation.InputAsset{ID: id, OwnerID: owner}, nil
}

func (recordInputs1300) OpenOwned(context.Context, generation.OwnerID, generation.AssetID) (generation.InputAsset, io.ReadCloser, error) {
	return generation.InputAsset{}, nil, &generation.Error{Code: generation.ErrUnavailable}
}

// #1300: a RecordOnly claim reads no bytes and keeps the owner rule; an outage
// is told apart from a refusal and is still a refusal to every turn.
func TestRecordOnlyClaimReadsNoBytes1300(t *testing.T) {
	resolver := &Resolver{inputs: recordInputs1300{}, inputAssetRoutes: []string{"/assets/{assetID}"}}
	check := func(owner, asset string, recordOnly bool) error {
		_, err := resolver.VerifyAttachment(context.Background(), owner, "session-1",
			chat.AttachmentRef{Kind: chat.AttachmentKindImage, URL: "/assets/" + asset, RecordOnly: recordOnly})
		return err
	}
	if err := check("owner-a", "upload-a", true); err != nil {
		t.Fatalf("record only: %v", err)
	}
	for _, claim := range [][2]string{{"owner-b", "upload-a"}, {"owner-a", "missing"}} {
		if err := check(claim[0], claim[1], true); !errors.Is(err, chat.ErrAttachmentRejected) || errors.Is(err, chat.ErrAttachmentUnverified) {
			t.Fatalf("%v: %v", claim, err)
		}
	}
	if err := check("owner-a", "upload-a", false); !errors.Is(err, chat.ErrAttachmentRejected) || !errors.Is(err, chat.ErrAttachmentUnverified) {
		t.Fatalf("outage: %v", err)
	}
}
