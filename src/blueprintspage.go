package main

import (
	"MeadowWorksTools/src/auth"
	"MeadowWorksTools/src/blueprints"
	"MeadowWorksTools/src/db"
	"MeadowWorksTools/src/places"
	"MeadowWorksTools/src/sde"
	"MeadowWorksTools/src/stockpile"
	"context"
	"log"
	"net/http"
	"time"
)

// The Blueprints pages list the blueprints the hourly refresh saved: My
// Blueprints those of every one of the user's characters, Corporation
// Blueprints those of their characters' corporations. Each shows which
// station or structure a blueprint is in and which hangar, division or
// container there.

// Blueprints page scopes, chosen with ?scope= on /blueprints.
const (
	blueprintScopeMine = "mine" // the user's characters' blueprints
	blueprintScopeCorp = "corp" // their corporations' blueprints
)

func renderBlueprints(w http.ResponseWriter, r *http.Request) {
	sess, _ := auth.CurrentSession(r)

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	scope := blueprintScopeMine
	if r.URL.Query().Get("scope") == blueprintScopeCorp {
		scope = blueprintScopeCorp
	}

	var ownerIDs []int64
	if scope == blueprintScopeCorp {
		corporationIDs, err := db.LoadUserCorporations(ctx, sess.UserID)
		if err != nil {
			log.Printf("renderBlueprints: corporations of user %d: %v", sess.UserID, err)
			http.Error(w, "could not load your corporations", http.StatusInternalServerError)
			return
		}
		ownerIDs = corporationIDs
	} else {
		linked, err := db.ListUserCharacters(ctx, sess.UserID)
		if err != nil {
			log.Printf("renderBlueprints: characters of user %d: %v", sess.UserID, err)
			http.Error(w, "could not load your characters", http.StatusInternalServerError)
			return
		}
		for _, character := range linked {
			ownerIDs = append(ownerIDs, character.CharacterID)
		}
	}

	rows, err := blueprintRows(ctx, sess.UserID, ownerIDs)
	if err != nil {
		log.Printf("renderBlueprints: user %d, %s: %v", sess.UserID, scope, err)
		http.Error(w, "could not load blueprints", http.StatusInternalServerError)
		return
	}

	data := struct {
		Scope      string
		Blueprints []blueprints.Row
	}{Scope: scope, Blueprints: rows}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := tmpl.ExecuteTemplate(w, "blueprints.html", data); err != nil {
		log.Printf("renderBlueprints: %v", err)
	}
}

// blueprintRows lists the owners' saved blueprints, each named, with the
// place and container it's in, identical ones added together.
func blueprintRows(ctx context.Context, userID int64, ownerIDs []int64) ([]blueprints.Row, error) {
	if len(ownerIDs) == 0 {
		return nil, nil
	}
	saved, err := db.LoadBlueprints(ctx, ownerIDs)
	if err != nil {
		return nil, err
	}
	names, err := db.LoadContainerNames(ctx, userID, ownerIDs)
	if err != nil {
		return nil, err
	}
	names.TypeName = sde.TypeName

	var placeIDs []int64
	seen := map[int64]bool{}
	for _, b := range saved {
		if b.PlaceID != 0 && !seen[b.PlaceID] {
			seen[b.PlaceID] = true
			placeIDs = append(placeIDs, b.PlaceID)
		}
	}
	placeByID, err := db.LoadPlaces(ctx, placeIDs)
	if err != nil {
		return nil, err
	}
	assets, err := db.LoadAssetsAtPlaces(ctx, ownerIDs, placeIDs)
	if err != nil {
		return nil, err
	}
	where := map[int64]stockpile.Where{}
	assetByID := map[int64]stockpile.Asset{}
	for placeID, list := range assets {
		where[placeID] = stockpile.NewWhere(placeID, list, names, sde.IsContainer)
		for _, a := range list {
			assetByID[a.ItemID] = a
		}
	}

	rows := make([]blueprints.Row, 0, len(saved))
	for _, b := range saved {
		row := blueprints.Row{
			TypeID:             b.TypeID,
			TypeName:           sde.TypeName(b.TypeID),
			IsCopy:             b.IsCopy(),
			IsOriginal:         !b.IsCopy() || sde.IsReactionFormula(b.TypeID),
			Runs:               b.Runs,
			MaterialEfficiency: b.MaterialEfficiency,
			TimeEfficiency:     b.TimeEfficiency,
			OwnerName:          names.Owners[b.OwnerID].Name,
			Location:           "Unknown location",
			Quantity:           b.Count(),
		}
		if row.TypeName == "" {
			row.TypeName = "Unknown type"
		}
		if row.OwnerName == "" {
			row.OwnerName = "Unknown"
		}
		if b.PlaceID != 0 {
			if p, ok := placeByID[b.PlaceID]; ok {
				row.Location = p.DisplayName()
			} else if places.IsStation(b.PlaceID) {
				row.Location = "Station not looked up yet"
			} else {
				row.Location = "Structure not looked up yet"
			}
			item := stockpile.Asset{OwnerID: b.OwnerID, ItemID: b.ItemID, TypeID: b.TypeID, LocationID: b.LocationID, Flag: b.Flag, Singleton: true}
			if w, ok := where[b.PlaceID]; ok {
				row.Container = w.Label(item)
			}
			if row.Container == "" {
				row.Container = otherContainer(b, assetByID)
			}
		}
		rows = append(rows, row)
	}
	return blueprints.Group(rows), nil
}

// otherContainer names where a blueprint is when it isn't in a hangar,
// division or container there: a delivery hangar or a ship.
func otherContainer(b blueprints.Saved, assetByID map[int64]stockpile.Asset) string {
	switch b.Flag {
	case "Deliveries", "CorpDeliveries":
		return "Deliveries"
	}
	if parent, ok := assetByID[b.LocationID]; ok && sde.IsShip(parent.TypeID) {
		return "In a " + sde.TypeName(parent.TypeID)
	}
	return "Elsewhere"
}
