package esi

import "context"

type Asset struct {
	ItemId          int64  `json:"item_id"`
	TypeId          int64  `json:"type_id"`
	Quantity        int64  `json:"quantity"`
	LocationId      int64  `json:"location_id"`
	LocationFlag    string `json:"location_flag"` // e.g. Hangar, CorpSAG1, Cargo
	LocationType    string `json:"location_type"` // station, solar_system, item or other
	IsSingleton     bool   `json:"is_singleton"`
	IsBlueprintCopy bool   `json:"is_blueprint_copy"`
}

// GetCharacterAssets needs the esi-assets.read_assets.v1 scope.
func (c *Client) GetCharacterAssets(ctx context.Context, characterId int64, accessToken string) ([]Asset, error) {
	return getPages[Asset](ctx, c, c.url("/characters/%d/assets", characterId), accessToken)
}

// GetCorporationAssets needs the esi-assets.read_corporation_assets.v1
// scope and the Director role.
func (c *Client) GetCorporationAssets(ctx context.Context, corporationId int64, accessToken string) ([]Asset, error) {
	return getPages[Asset](ctx, c, c.url("/corporations/%d/assets", corporationId), accessToken)
}

// AssetName is the name a player gave one of their items, such as a station
// container. Unnamed items come back as "None".
type AssetName struct {
	ItemId int64  `json:"item_id"`
	Name   string `json:"name"`
}

// assetNamesPerCall is the most item IDs ESI takes in one names request.
const assetNamesPerCall = 1000

// GetCharacterAssetNames looks up the names of the character's items, which
// must all be singletons (assembled containers, ships and the like); ESI
// refuses the whole request otherwise. Needs esi-assets.read_assets.v1.
func (c *Client) GetCharacterAssetNames(ctx context.Context, characterId int64, itemIDs []int64, accessToken string) ([]AssetName, error) {
	return c.assetNames(ctx, c.url("/characters/%d/assets/names", characterId), itemIDs, accessToken)
}

// GetCorporationAssetNames is GetCharacterAssetNames for a corporation's
// items. Needs esi-assets.read_corporation_assets.v1 and the Director role.
func (c *Client) GetCorporationAssetNames(ctx context.Context, corporationId int64, itemIDs []int64, accessToken string) ([]AssetName, error) {
	return c.assetNames(ctx, c.url("/corporations/%d/assets/names", corporationId), itemIDs, accessToken)
}

func (c *Client) assetNames(ctx context.Context, url string, itemIDs []int64, accessToken string) ([]AssetName, error) {
	var names []AssetName
	for start := 0; start < len(itemIDs); start += assetNamesPerCall {
		chunk := itemIDs[start:min(start+assetNamesPerCall, len(itemIDs))]
		var resolved []AssetName
		if _, err := c.doWithRetry(ctx, "POST", url, accessToken, chunk, &resolved); err != nil {
			return nil, err
		}
		names = append(names, resolved...)
	}
	return names, nil
}
