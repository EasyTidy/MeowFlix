package emby

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
)

// SetFavorite adds or removes one item from the user's favorites
// (POST/DELETE /Users/{userId}/FavoriteItems/{itemId}).
func (c *Client) SetFavorite(ctx context.Context, itemID string, favorite bool) error {
	return c.userFlag(ctx, "FavoriteItems", itemID, favorite)
}

// SetPlayed marks one item played or unplayed
// (POST/DELETE /Users/{userId}/PlayedItems/{itemId}). Emby cascades a series
// to its episodes.
func (c *Client) SetPlayed(ctx context.Context, itemID string, played bool) error {
	return c.userFlag(ctx, "PlayedItems", itemID, played)
}

// userFlag posts or deletes one user-state entry. A 2xx is the whole response;
// the server answers with the updated item, which the page re-reads anyway.
func (c *Client) userFlag(ctx context.Context, collection, itemID string, on bool) error {
	u, err := c.user()
	if err != nil {
		return err
	}
	method := http.MethodDelete
	if on {
		method = http.MethodPost
	}
	path := "/Users/" + u + "/" + collection + "/" + url.PathEscape(itemID)
	if err := c.doJSON(ctx, method, path, nil, nil); err != nil {
		return fmt.Errorf("%s %s: %w", collection, itemID, err)
	}
	return nil
}
