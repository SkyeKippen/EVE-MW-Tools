package main

import (
	"MeadowWorksTools/src/auth"
	"MeadowWorksTools/src/db"
	"MeadowWorksTools/src/sde"
	"MeadowWorksTools/src/stockpile"
	"context"
	"errors"
	"log"
	"net/http"
	"slices"
	"strconv"
)

// A stockpile at a station or structure can be narrowed to one container
// there: a character's personal hangar, a corporation hangar division, or a
// station container or other cargo container in one of those. Its items are
// then counted only inside that container, including in containers within
// it, from the assets the hourly refresh saved. A container that has gone
// from the place, by being moved, repackaged or destroyed, isn't followed:
// the stockpile shows it as not found.

// errNoSuchContainer means the picked container isn't one of the user's at
// the place.
var errNoSuchContainer = errors.New("no such container")

// containerOwners returns the user's characters and corporations, with the
// names their containers are labelled with.
func containerOwners(ctx context.Context, userID int64) (map[int64]stockpile.Owner, stockpile.Names, error) {
	ownerIDs, err := userOwners(ctx, userID)
	if err != nil {
		return nil, stockpile.Names{}, err
	}
	names, err := db.LoadContainerNames(ctx, userID, ownerIDs)
	if err != nil {
		return nil, names, err
	}
	names.TypeName = sde.TypeName
	owners := map[int64]stockpile.Owner{}
	for _, id := range ownerIDs {
		owner, ok := names.Owners[id]
		if !ok {
			// a corporation whose name the refresh hasn't saved yet
			owner = stockpile.Owner{ID: id, Corporation: true}
			names.Owners[id] = owner
		}
		owners[id] = owner
	}
	return owners, names, nil
}

// containerChoices lists the containers at the place that the user's
// stockpiles there can be narrowed to.
func containerChoices(ctx context.Context, userID, placeID int64) ([]stockpile.Choice, error) {
	owners, names, err := containerOwners(ctx, userID)
	if err != nil {
		return nil, err
	}
	ownerIDs := make([]int64, 0, len(owners))
	for id := range owners {
		ownerIDs = append(ownerIDs, id)
	}
	assets, err := db.LoadAssetsAtPlaces(ctx, ownerIDs, []int64{placeID})
	if err != nil {
		return nil, err
	}
	return stockpile.Choices(placeID, owners, assets[placeID], names, sde.IsContainer), nil
}

// pickedContainer reads a container picked for a stockpile at the place
// from a form value, nil for the whole place. It's errNoSuchContainer when
// the value isn't one of the containers offered there.
func pickedContainer(ctx context.Context, userID, placeID int64, value string) (*stockpile.Container, error) {
	if value == "" {
		return nil, nil
	}
	c, ok := stockpile.ParseContainer(value)
	if !ok {
		return nil, errNoSuchContainer
	}
	choices, err := containerChoices(ctx, userID, placeID)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(choices, func(choice stockpile.Choice) bool { return choice.Value == c.Value() })
	if i < 0 {
		return nil, errNoSuchContainer
	}
	c.Label = choices[i].Label
	return &c, nil
}

// loadContainerStock counts what's in the container of each of the list's
// stockpiles narrowed to one, by stockpile ID. A container owned by a
// character or corporation the user no longer has counts as not found.
func loadContainerStock(ctx context.Context, userID int64, list []stockpile.Stockpile) (map[int64]stockpile.ContainerStock, error) {
	placeIDs, ownerIDs := stockpile.ContainerIDs(list)
	stock := map[int64]stockpile.ContainerStock{}
	if len(placeIDs) == 0 {
		return stock, nil
	}
	owners, names, err := containerOwners(ctx, userID)
	if err != nil {
		return nil, err
	}
	assets, err := db.LoadAssetsAtPlaces(ctx, ownerIDs, placeIDs)
	if err != nil {
		return nil, err
	}
	blueprints, err := db.LoadBlueprintsAtPlaces(ctx, ownerIDs, placeIDs)
	if err != nil {
		return nil, err
	}
	for _, s := range list {
		if s.Container == nil {
			continue
		}
		if _, ours := owners[s.Container.OwnerID]; !ours {
			stock[s.StockpileId] = stockpile.ContainerStock{}
			continue
		}
		placeID := s.Place.LocationID
		stock[s.StockpileId] = stockpile.InContainer(*s.Container, placeID, assets[placeID], blueprints[placeID], names, sde.IsContainer)
	}
	return stock, nil
}

// handleContainerChoices returns, as JSON, the containers at ?place_id=
// that a stockpile there can be narrowed to, for the New Stockpile dialog
// and Change Container.
func handleContainerChoices(w http.ResponseWriter, r *http.Request) {
	sess, _ := auth.CurrentSession(r)
	placeID, _ := strconv.ParseInt(r.URL.Query().Get("place_id"), 10, 64)
	choices := []stockpile.Choice{}
	if placeID != 0 {
		found, err := containerChoices(r.Context(), sess.UserID, placeID)
		if err != nil {
			log.Printf("handleContainerChoices: %v", err)
			http.Error(w, "container lookup failed", http.StatusInternalServerError)
			return
		}
		if found != nil {
			choices = found
		}
	}
	writeJSON(w, choices)
}

// handleSetContainer narrows a stockpile at a station or structure to one
// container there, or with no container, counts the whole place again.
func handleSetContainer(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	sess, _ := auth.CurrentSession(r)
	id, _ := strconv.ParseInt(r.FormValue("stockpile_id"), 10, 64)
	list, err := db.ListStockpiles(r.Context(), sess.UserID)
	if err != nil {
		log.Printf("handleSetContainer: %v", err)
		http.Error(w, "could not change the stockpile", http.StatusInternalServerError)
		return
	}
	i := slices.IndexFunc(list, func(s stockpile.Stockpile) bool { return s.StockpileId == id })
	if i < 0 || list[i].SystemWide {
		backToStockpiles(w, r, 0, "", "Only a stockpile at a station or structure can count one container.")
		return
	}
	container, err := pickedContainer(r.Context(), sess.UserID, list[i].Place.LocationID, r.FormValue("container"))
	if errors.Is(err, errNoSuchContainer) {
		backToStockpiles(w, r, id, "", "That container isn't at "+list[i].Place.DisplayName()+" any more. Pick another one.")
		return
	}
	if err == nil {
		err = db.SetStockpileContainer(r.Context(), sess.UserID, id, container)
	}
	if err != nil {
		log.Printf("handleSetContainer: %v", err)
		http.Error(w, "could not change the stockpile", http.StatusInternalServerError)
		return
	}
	message := "The stockpile now counts all of " + list[i].Place.DisplayName() + "."
	if container != nil {
		message = "The stockpile now counts only " + container.Label + "."
	}
	backToStockpiles(w, r, id, message, "")
}
