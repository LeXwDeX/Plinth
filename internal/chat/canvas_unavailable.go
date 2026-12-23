package chat

import (
	"context"
	"errors"
)

// UnavailableCanvasLayers names the picture layers of the session's saved
// board that a turn started now could not give the Agent (#1300): the project
// no longer registers the picture another session made, the session moved to
// another project, or the picture is gone. It applies the rule the board
// snapshot of a turn applies (verifyTurnClaim) and changes nothing. The page
// asks after every save, so an upload is checked by its record, not its bytes;
// a storage failure is an error, never a picture reported as unusable.
func (service *Service) UnavailableCanvasLayers(ctx context.Context, ownerID, sessionID string) ([]string, error) {
	projectID, found, err := service.repository.SessionProject(ctx, ownerID, sessionID)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, ErrSessionNotFound
	}
	if service.canvas == nil || service.attachments == nil {
		return nil, nil
	}
	board, found, err := service.canvas.Board(ctx, ownerID, sessionID)
	if err != nil || !found {
		return nil, err
	}
	command := StartTurn{OwnerID: ownerID, SessionID: sessionID, Options: TurnOptions{ProjectID: projectID}}
	readable := map[string]bool{}
	var result []string
	for _, layer := range board.Layers {
		if layer.Type != canvasImageLayer || layer.ImageURL == "" {
			continue
		}
		usable, checked := readable[layer.ImageURL]
		if !checked {
			picture, err := service.verifyTurnClaim(ctx, command, AttachmentRef{Kind: AttachmentKindImage, URL: layer.ImageURL, RecordOnly: true})
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if errors.Is(err, ErrAttachmentUnverified) {
				return nil, err
			}
			usable = err == nil && picture.URL != ""
			readable[layer.ImageURL] = usable
		}
		if !usable {
			result = append(result, layer.ID)
		}
	}
	return result, nil
}
