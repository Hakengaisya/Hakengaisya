package client

import (
	"context"
	"net/http"
	"net/url"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func (c *Client) Roadmap(ctx context.Context, room string, changes []domain.RoadmapChange) ([]domain.RoadmapItem, error) {
	slug, err := domain.ValidateSlug(room)
	if err != nil {
		return nil, err
	}
	method := http.MethodGet
	var body any
	if changes != nil {
		method = http.MethodPost
		body = map[string]any{"changes": changes}
	}
	var out struct {
		Items []domain.RoadmapItem `json:"items"`
	}
	if err = c.doJSON(ctx, method, "/api/v1/rooms/"+url.PathEscape(slug)+"/roadmap", body, &out); err != nil {
		return nil, err
	}
	return out.Items, nil
}
