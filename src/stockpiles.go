package main

import (
	"MeadowWorksTools/src/auth"
	"MeadowWorksTools/src/db"
	"MeadowWorksTools/src/places"
	"MeadowWorksTools/src/prices"
	"MeadowWorksTools/src/refresh"
	"MeadowWorksTools/src/sde"
	"MeadowWorksTools/src/stockpile"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// Each signed-in user has their own stockpiles. A stockpile is counted
// against everything the user's characters and their corporations have at
// its station or structure, or, for a system-wide one, at every station and
// structure in its solar system, as saved by the hourly refresh.

const (
	suggestionMinChars = 3
	suggestionLimit    = 10
	maxNameLength      = 100
)

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("writeJSON: %v", err)
	}
}

// userOwners returns the IDs of the user's characters and of their player
// corporations, whose saved assets the user's pages count.
func userOwners(ctx context.Context, userID int64) ([]int64, error) {
	linked, err := db.ListUserCharacters(ctx, userID)
	if err != nil {
		return nil, err
	}
	owners := make([]int64, 0, len(linked))
	for _, character := range linked {
		owners = append(owners, character.CharacterID)
	}
	corporationIDs, err := db.LoadUserCorporations(ctx, userID)
	if err != nil {
		return nil, err
	}
	return append(owners, corporationIDs...), nil
}

func renderStockpiles(w http.ResponseWriter, r *http.Request) {
	sess, _ := auth.CurrentSession(r)

	list, err := listStockpiles(r.Context(), sess.UserID)
	if err != nil {
		log.Printf("renderStockpiles: %v", err)
		http.Error(w, "could not load stockpiles", http.StatusInternalServerError)
		return
	}
	// name each container as it's called now, and flag the ones gone
	if inContainer, err := loadContainerStock(r.Context(), sess.UserID, list); err != nil {
		log.Printf("renderStockpiles: containers: %v", err)
	} else {
		for _, s := range list {
			if s.Container == nil {
				continue
			}
			found := inContainer[s.StockpileId]
			s.Container.Missing = !found.Found
			if found.Found {
				s.Container.Label = found.Label
			}
		}
	}
	open, _ := strconv.ParseInt(r.URL.Query().Get("open"), 10, 64)

	data := struct {
		CharacterName string
		Stockpiles    []stockpile.Stockpile
		Open          int64                           // the stockpile to show expanded
		MergeTargets  map[int64][]stockpile.Stockpile // other stockpiles in each one's system
		Generators    map[int64][]stockpile.Stockpile // stockpiles generated from each one
		Rigs          []stockpile.Rig
		Defaults      stockpile.Generation
		Message       string
		Error         string
		KindItem      string
		KindRuns      string
	}{
		CharacterName: sess.CharacterName,
		Stockpiles:    list,
		Open:          open,
		MergeTargets:  stockpile.MergeTargets(list),
		Generators:    stockpile.Generators(list),
		Rigs:          stockpile.Rigs,
		Defaults:      stockpile.DefaultGeneration(),
		Message:       r.URL.Query().Get("message"),
		Error:         r.URL.Query().Get("error"),
		KindItem:      stockpile.KindItem,
		KindRuns:      stockpile.KindBlueprintRuns,
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := tmpl.ExecuteTemplate(w, "stockpiles.html", data); err != nil {
		log.Printf("renderStockpiles: %v", err)
	}
}

// backToStockpiles redirects to the Stockpiles page, showing a message or an
// error, with stockpile open expanded (0 for none).
func backToStockpiles(w http.ResponseWriter, r *http.Request, open int64, message, errMessage string) {
	q := url.Values{}
	if open != 0 {
		q.Set("open", strconv.FormatInt(open, 10))
	}
	if message != "" {
		q.Set("message", message)
	}
	if errMessage != "" {
		q.Set("error", errMessage)
	}
	target := "/stockpiles"
	if len(q) > 0 {
		target += "?" + q.Encode()
	}
	if open != 0 {
		target += fmt.Sprintf("#stockpile-%d", open)
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

func handleCreateStockpile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	sess, _ := auth.CurrentSession(r)

	name := strings.TrimSpace(r.FormValue("name"))
	systemWide := r.FormValue("scope") == "system"
	placeID, _ := strconv.ParseInt(r.FormValue("structure_id"), 10, 64)
	systemID, _ := strconv.ParseInt(r.FormValue("system_id"), 10, 64)
	switch {
	case name == "":
		backToStockpiles(w, r, 0, "", "Give the stockpile a name.")
		return
	case len([]rune(name)) > maxNameLength:
		backToStockpiles(w, r, 0, "", fmt.Sprintf("Stockpile names can be up to %d characters.", maxNameLength))
		return
	case systemWide && systemID == 0:
		backToStockpiles(w, r, 0, "", "Pick a solar system from the suggestions.")
		return
	case !systemWide && placeID == 0:
		backToStockpiles(w, r, 0, "", "Pick a station or structure from the suggestions.")
		return
	}
	g, err := generationFromForm(r)
	var bad errBadGeneration
	if errors.As(err, &bad) {
		backToStockpiles(w, r, 0, "", bad.Error())
		return
	}
	cascade := g != nil && r.FormValue("cascade") != ""

	var id int64
	var container *stockpile.Container
	if systemWide {
		id, err = db.CreateSystemStockpile(r.Context(), sess.UserID, name, systemID, sess.CharacterID, sess.CharacterName)
	} else {
		container, err = pickedContainer(r.Context(), sess.UserID, placeID, r.FormValue("container"))
		if errors.Is(err, errNoSuchContainer) {
			backToStockpiles(w, r, 0, "", "That container isn't at the station or structure any more. Pick another one.")
			return
		}
		if err == nil {
			id, err = db.CreateStockpile(r.Context(), sess.UserID, name, placeID, container, sess.CharacterID, sess.CharacterName)
		}
	}
	if errors.Is(err, stockpile.ErrNotFound) {
		backToStockpiles(w, r, 0, "", "That isn't a place we know about. Pick one from the suggestions.")
		return
	}
	if err != nil {
		log.Printf("handleCreateStockpile: %v", err)
		http.Error(w, "could not create the stockpile", http.StatusInternalServerError)
		return
	}
	if g == nil {
		backToStockpiles(w, r, id, "Created "+name+".", "")
		return
	}
	if err := db.SetStockpileGeneration(r.Context(), sess.UserID, id, g); err != nil {
		if errors.Is(err, stockpile.ErrNotFound) {
			backToStockpiles(w, r, id, "", "Created "+name+", but the stockpile to generate it from no longer exists, so it's a plain stockpile.")
			return
		}
		log.Printf("handleCreateStockpile: generation: %v", err)
		http.Error(w, "could not set up the generated stockpile", http.StatusInternalServerError)
		return
	}
	if !cascade {
		backToStockpiles(w, r, id, "Created "+name+".", "")
		return
	}
	made, err := createCascade(r.Context(), sess.UserID, sess, id, name, *g, placeID, systemID, container)
	if err != nil {
		log.Printf("handleCreateStockpile: cascade: %v", err)
		backToStockpiles(w, r, id, "", fmt.Sprintf("Created %d stockpiles from %s, then something went wrong making the next one. Try Cascade again from the last one.", made, name))
		return
	}
	if made == 1 {
		backToStockpiles(w, r, id, "Created "+name+". Nothing in it can be built further, so no more tiers were needed.", "")
		return
	}
	backToStockpiles(w, r, id, fmt.Sprintf("Created %s and %d more tiers, down to raw materials.", name, made-1), "")
}

// handleMakeSystemWide turns a stockpile at a station or structure into one
// counting its whole solar system.
func handleMakeSystemWide(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	sess, _ := auth.CurrentSession(r)
	id, _ := strconv.ParseInt(r.FormValue("stockpile_id"), 10, 64)
	err := db.MakeStockpileSystemWide(r.Context(), sess.UserID, id)
	if errors.Is(err, stockpile.ErrNotFound) {
		backToStockpiles(w, r, id, "", "That stockpile's solar system isn't known yet. Try again after the next hourly refresh.")
		return
	}
	if err != nil {
		log.Printf("handleMakeSystemWide: %v", err)
		http.Error(w, "could not change the stockpile", http.StatusInternalServerError)
		return
	}
	backToStockpiles(w, r, id, "The stockpile now counts its whole system.", "")
}

// handleMergeStockpile moves a stockpile's items into another of the
// user's stockpiles and deletes it.
func handleMergeStockpile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	sess, _ := auth.CurrentSession(r)
	from, _ := strconv.ParseInt(r.FormValue("stockpile_id"), 10, 64)
	into, _ := strconv.ParseInt(r.FormValue("into_id"), 10, 64)
	err := db.MergeStockpile(r.Context(), sess.UserID, from, into)
	if errors.Is(err, stockpile.ErrNotFound) {
		backToStockpiles(w, r, from, "", "Pick another of your stockpiles to merge into.")
		return
	}
	if err != nil {
		log.Printf("handleMergeStockpile: %v", err)
		http.Error(w, "could not merge the stockpiles", http.StatusInternalServerError)
		return
	}
	backToStockpiles(w, r, into, "Merged the stockpiles.", "")
}

func handleDeleteStockpile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	sess, _ := auth.CurrentSession(r)
	id, _ := strconv.ParseInt(r.FormValue("stockpile_id"), 10, 64)
	if err := db.DeleteStockpile(r.Context(), sess.UserID, id); err != nil {
		log.Printf("handleDeleteStockpile: %v", err)
		http.Error(w, "could not delete the stockpile", http.StatusInternalServerError)
		return
	}
	backToStockpiles(w, r, 0, "Deleted the stockpile.", "")
}

func handleAddStockpileItem(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	sess, _ := auth.CurrentSession(r)
	stockpileID, _ := strconv.ParseInt(r.FormValue("stockpile_id"), 10, 64)
	typeID, _ := strconv.ParseInt(r.FormValue("type_id"), 10, 64)
	kind := r.FormValue("kind")
	if kind != stockpile.KindBlueprintRuns {
		kind = stockpile.KindItem
	}

	t, ok := sde.Get(typeID)
	if !ok {
		backToStockpiles(w, r, stockpileID, "", "Pick an item from the suggestions.")
		return
	}
	if kind == stockpile.KindBlueprintRuns && !t.IsBlueprint {
		backToStockpiles(w, r, stockpileID, "", t.Name+" isn't a blueprint, so it can't be added as blueprint runs.")
		return
	}
	quantity, ok := stockpile.ParseQuantity(r.FormValue("quantity"))
	if !ok {
		backToStockpiles(w, r, stockpileID, "", "Enter a whole number above 0, like 1200, 1,200 or 1.2k.")
		return
	}

	err := db.SetStockpileItem(r.Context(), sess.UserID, stockpileID,
		stockpile.Item{TypeId: t.ID, Name: t.Name, Kind: kind, Quantity: quantity})
	if errors.Is(err, stockpile.ErrNotFound) {
		backToStockpiles(w, r, 0, "", "That stockpile no longer exists.")
		return
	}
	if err != nil {
		log.Printf("handleAddStockpileItem: %v", err)
		http.Error(w, "could not add the item", http.StatusInternalServerError)
		return
	}
	backToStockpiles(w, r, stockpileID, "", "")
}

func handleRemoveStockpileItem(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	sess, _ := auth.CurrentSession(r)
	stockpileID, _ := strconv.ParseInt(r.FormValue("stockpile_id"), 10, 64)
	itemID, _ := strconv.ParseInt(r.FormValue("stockpile_item_id"), 10, 64)
	if err := db.RemoveStockpileItem(r.Context(), sess.UserID, stockpileID, itemID); err != nil {
		log.Printf("handleRemoveStockpileItem: %v", err)
		http.Error(w, "could not remove the item", http.StatusInternalServerError)
		return
	}
	backToStockpiles(w, r, stockpileID, "", "")
}

// handleStockpileCounts returns, as JSON, how many of each stockpile item the
// user's characters and corporations have at the stockpile's station or
// structure, or in its whole system, keyed "<stockpileId>-<typeId>", from
// the assets the hourly refresh saved. Blueprint runs are the runs left on
// every copy there, or BPO when there's an original. System-wide stockpiles
// also get each item broken down by station and structure.
//
// The response also says whose assets and blueprints are saved, so the page
// can explain a missing count.
func handleStockpileCounts(w http.ResponseWriter, r *http.Request) {
	sess, _ := auth.CurrentSession(r)
	counts, err := loadStockpileCounts(r.Context(), sess.UserID)
	if err != nil {
		if r.Context().Err() != nil {
			return // the page was closed or reloaded
		}
		log.Printf("handleStockpileCounts: user %d: %v", sess.UserID, err)
		http.Error(w, "could not load saved assets", http.StatusInternalServerError)
		return
	}
	writeJSON(w, counts)
}

type stockpileCountsResponse struct {
	Counts              map[string]int64                  `json:"counts"`
	Runs                map[string]db.BlueprintRuns       `json:"runs"`
	Places              map[string][]stockpile.PlaceCount `json:"places"`            // system-wide stockpiles, by station and structure
	MissingContainers   []int64                           `json:"missingContainers"` // stockpiles whose container is gone
	CharacterAssets     bool                              `json:"characterAssets"`
	CorpAssets          bool                              `json:"corpAssets"`
	CharacterBlueprints bool                              `json:"characterBlueprints"`
	CorpBlueprints      bool                              `json:"corpBlueprints"`
	Prices              map[int64]float64                 `json:"prices"` // Jita sell price of items, by type ID
	// InProduction is how many of each item type the running manufacturing
	// and reaction jobs of the user's characters will make, by type ID, with
	// unrefined reaction products counted as what they reprocess into; nil
	// when that couldn't be worked out (e.g. the SDE is still loading).
	InProduction map[int64]int64 `json:"inProduction"`
	// ProductionSources says which jobs each InProduction total comes
	// from, most jobs first, by type ID.
	ProductionSources map[int64][]stockpile.ProductionSource `json:"productionSources"`
}

func loadStockpileCounts(ctx context.Context, userID int64) (stockpileCountsResponse, error) {
	var res stockpileCountsResponse
	list, err := listStockpiles(ctx, userID)
	if err != nil {
		return res, fmt.Errorf("stockpiles: %w", err)
	}
	owners, err := userOwners(ctx, userID)
	if err != nil {
		return res, fmt.Errorf("characters: %w", err)
	}

	var systemIDs, typeIDs []int64
	for _, s := range list {
		if s.SystemWide {
			systemIDs = append(systemIDs, s.System.ID)
		}
		for _, item := range s.Items {
			if item.Kind == stockpile.KindItem {
				typeIDs = append(typeIDs, item.TypeId)
			}
		}
	}
	inSystem, err := db.LoadPlacesInSystems(ctx, systemIDs)
	if err != nil {
		return res, fmt.Errorf("places: %w", err)
	}
	placeIDs := stockpile.PlaceIDs(list, inSystem)

	stock, err := db.LoadStockAtPlaces(ctx, owners, placeIDs)
	if err != nil {
		return res, fmt.Errorf("assets: %w", err)
	}
	runs, err := db.LoadBlueprintRunsAtPlaces(ctx, owners, placeIDs)
	if err != nil {
		return res, fmt.Errorf("blueprints: %w", err)
	}
	savedAssets, savedBlueprints, err := db.SavedOwnerData(ctx, owners)
	if err != nil {
		return res, fmt.Errorf("saved owners: %w", err)
	}
	if res.Prices, err = db.LoadLatestJitaPrices(ctx, typeIDs); err != nil {
		return res, fmt.Errorf("prices: %w", err)
	}
	inContainer, err := loadContainerStock(ctx, userID, list)
	if err != nil {
		return res, fmt.Errorf("containers: %w", err)
	}
	if production, err := loadInProduction(ctx, userID); err != nil {
		// the rest of the page still works without it
		log.Printf("loadStockpileCounts: user %d: in production: %v", userID, err)
	} else {
		res.InProduction, res.ProductionSources = production.Units, production.Sources
	}
	counts := stockpile.Count(list, inSystem, stock, runs, inContainer)
	res.Counts, res.Runs, res.Places = counts.Units, counts.Runs, counts.Places
	res.MissingContainers = counts.MissingContainers
	res.CharacterAssets, res.CorpAssets = savedAssets[db.OwnerCharacter], savedAssets[db.OwnerCorporation]
	res.CharacterBlueprints, res.CorpBlueprints = savedBlueprints[db.OwnerCharacter], savedBlueprints[db.OwnerCorporation]
	return res, nil
}

// loadInProduction adds up, by product type, what the running, paused and
// ready-to-deliver manufacturing and reaction jobs installed by the user's
// characters will make, from their own and their corporations' saved job
// lists, and which jobs it comes from. Corpmates' jobs never count. An
// unrefined reaction product counts as what it reprocesses into, not as
// itself. It reads only the DB and the SDE.
func loadInProduction(ctx context.Context, userID int64) (stockpile.Production, error) {
	linked, err := db.ListUserCharacters(ctx, userID)
	if err != nil {
		return stockpile.Production{}, fmt.Errorf("characters: %w", err)
	}
	characterIDs := make([]int64, 0, len(linked))
	for _, character := range linked {
		characterIDs = append(characterIDs, character.CharacterID)
	}
	jobs, err := refresh.ActiveJobs(ctx, characterIDs)
	if err != nil {
		return stockpile.Production{}, err
	}
	outputs := make([]stockpile.JobOutput, 0, len(jobs))
	for _, job := range jobs {
		outputs = append(outputs, stockpile.JobOutput{ProductTypeID: job.ProductTypeID, Units: job.Units})
	}
	_, unrefined, err := refresh.ReactionValuing()
	if err != nil {
		return stockpile.Production{}, fmt.Errorf("unrefined reactions: %w", err)
	}
	production := stockpile.InProduction(outputs, unrefined, prices.UnrefinedYield)
	for _, sources := range production.Sources {
		for i := range sources {
			sources[i].Name = sde.TypeName(sources[i].ProductTypeID)
		}
	}
	return production, nil
}

// handleItemSuggestions returns item types matching ?q= as JSON, for the Add
// Item dialog. ?kind=blueprint_runs suggests only blueprints.
func handleItemSuggestions(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	items := []sde.Item{}
	if len([]rune(q)) >= suggestionMinChars {
		var err error
		items, err = sde.Search(q, r.URL.Query().Get("kind") == stockpile.KindBlueprintRuns, suggestionLimit)
		if err != nil {
			log.Printf("handleItemSuggestions: %v", err)
			http.Error(w, "item lookup failed", http.StatusInternalServerError)
			return
		}
	}
	writeJSON(w, items)
}

// handleStructureSuggestions returns, as JSON, the stations and structures
// matching ?q= where the user's characters or corporations have something,
// for the New Stockpile dialog.
func handleStructureSuggestions(w http.ResponseWriter, r *http.Request) {
	sess, _ := auth.CurrentSession(r)
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	found := []places.Place{}
	if len([]rune(q)) >= suggestionMinChars {
		owners, err := userOwners(r.Context(), sess.UserID)
		if err == nil {
			found, err = db.SearchOwnerPlaces(r.Context(), owners, q, suggestionLimit)
		}
		if err != nil {
			log.Printf("handleStructureSuggestions: %v", err)
			http.Error(w, "structure lookup failed", http.StatusInternalServerError)
			return
		}
	}
	writeJSON(w, found)
}

// handleSystemSuggestions returns, as JSON, the solar systems matching ?q=
// where the user's characters or corporations have something at a saved
// station or structure, for the New Stockpile dialog.
func handleSystemSuggestions(w http.ResponseWriter, r *http.Request) {
	sess, _ := auth.CurrentSession(r)
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	found := []places.System{}
	if len([]rune(q)) >= suggestionMinChars {
		owners, err := userOwners(r.Context(), sess.UserID)
		if err == nil {
			found, err = db.SearchOwnerSystems(r.Context(), owners, q, suggestionLimit)
		}
		if err != nil {
			log.Printf("handleSystemSuggestions: %v", err)
			http.Error(w, "system lookup failed", http.StatusInternalServerError)
			return
		}
	}
	writeJSON(w, found)
}
