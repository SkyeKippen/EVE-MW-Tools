package main

import (
	"MeadowWorksTools/src/auth"
	"MeadowWorksTools/src/db"
	"MeadowWorksTools/src/sde"
	"MeadowWorksTools/src/stockpile"
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

// Generated stockpiles want what it takes to build another stockpile's
// items. Their items are worked out from the SDE every time the stockpiles
// are loaded; see stockpile.Generate.

// sdeRecipes looks up how things are made in the SDE, for stockpile.Generate.
type sdeRecipes struct{}

func toRecipe(r sde.Recipe) stockpile.Recipe {
	return stockpile.Recipe{Reaction: r.Reaction, Units: r.Units, Materials: r.Materials, MetaGroupID: r.MetaGroupID}
}

func (sdeRecipes) ForProduct(typeID int64) (stockpile.Recipe, bool) {
	r, ok := sde.RecipeFor(typeID)
	return toRecipe(r), ok
}

func (sdeRecipes) ForBlueprint(blueprintID int64) (stockpile.Recipe, bool) {
	r, ok := sde.BlueprintRecipe(blueprintID)
	return toRecipe(r), ok
}

func (sdeRecipes) Name(typeID int64) string {
	if name := sde.TypeName(typeID); name != "" {
		return name
	}
	return fmt.Sprintf("Type %d", typeID)
}

// recipes is the SDE's recipes, or nil while it's still loading.
func recipes() stockpile.Recipes {
	if !sde.Loaded() {
		return nil
	}
	return sdeRecipes{}
}

// listStockpiles is the user's stockpiles, with the items of generated ones
// worked out. Pages use it instead of db.ListStockpiles.
func listStockpiles(ctx context.Context, userID int64) ([]stockpile.Stockpile, error) {
	list, err := db.ListStockpiles(ctx, userID)
	if err != nil {
		return nil, err
	}
	stockpile.Generate(list, recipes())
	return list, nil
}

// errBadGeneration is a generation setting out of range; its text says
// which.
type errBadGeneration string

func (e errBadGeneration) Error() string { return string(e) }

// generationFromForm reads the Generate From settings of the New Stockpile
// and Edit Stockpile dialogs: nil when no source stockpile is picked.
func generationFromForm(r *http.Request) (*stockpile.Generation, error) {
	sourceID, _ := strconv.ParseInt(r.FormValue("source_id"), 10, 64)
	if sourceID == 0 {
		return nil, nil
	}
	g := stockpile.DefaultGeneration()
	g.SourceID = sourceID
	number := func(field string, low, high int64, into *int64, what string) error {
		text := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(r.FormValue(field)), "%"))
		if text == "" {
			return nil // keep the default
		}
		n, err := strconv.ParseInt(text, 10, 64)
		if err != nil || n < low || n > high {
			return errBadGeneration(fmt.Sprintf("%s has to be a whole number from %d to %d.", what, low, high))
		}
		*into = n
		return nil
	}
	for _, field := range []struct {
		name      string
		low, high int64
		into      *int64
		what      string
	}{
		{"source_percent", 1, stockpile.MaxPercent, &g.Percent, "The percent"},
		{"me_tech1", 0, stockpile.MaxME, &g.METech1, "T1 blueprint ME"},
		{"me_tech2", 0, stockpile.MaxME, &g.METech2, "T2 blueprint ME"},
		{"me_faction", 0, stockpile.MaxME, &g.MEFaction, "Faction blueprint ME"},
	} {
		if err := number(field.name, field.low, field.high, field.into, field.what); err != nil {
			return nil, err
		}
	}
	if rig := r.FormValue("rig"); rig != "" {
		if _, ok := stockpile.FindRig(rig); !ok {
			return nil, errBadGeneration("Pick a rig choice from the list.")
		}
		g.Rig = rig
	}
	return &g, nil
}

// createCascade makes the stockpiles after the first one that Cascade
// Stockpile Needs asks for: each generated from the one before at 100%,
// with the same settings and place, until one has nothing left that can be
// built. first is the first generated stockpile, already made. It returns
// how many it made in all, the first included.
func createCascade(ctx context.Context, userID int64, sess *auth.Session, first int64, name string,
	g stockpile.Generation, placeID, systemID int64, container *stockpile.Container) (int, error) {
	rec := recipes()
	if rec == nil {
		return 1, nil
	}
	list, err := db.ListStockpiles(ctx, userID)
	if err != nil {
		return 1, err
	}
	i := slices.IndexFunc(list, func(s stockpile.Stockpile) bool { return s.StockpileId == g.SourceID })
	if i < 0 {
		return 1, nil
	}
	stockpile.Generate(list, rec)
	tiers := stockpile.CascadeTiers(list[i].Items, g, rec)
	previous := first
	for tier := 2; tier <= tiers; tier++ {
		tierName := fmt.Sprintf("%s (Tier %d)", name, tier)
		if len([]rune(tierName)) > maxNameLength {
			tierName = string([]rune(tierName)[:maxNameLength])
		}
		var id int64
		if systemID != 0 {
			id, err = db.CreateSystemStockpile(ctx, userID, tierName, systemID, sess.CharacterID, sess.CharacterName)
		} else {
			id, err = db.CreateStockpile(ctx, userID, tierName, placeID, container, sess.CharacterID, sess.CharacterName)
		}
		if err != nil {
			return tier - 1, err
		}
		next := g
		next.SourceID = previous
		next.Percent = 100 // the first tier already took the percent
		if err := db.SetStockpileGeneration(ctx, userID, id, &next); err != nil {
			return tier - 1, err
		}
		previous = id
	}
	return tiers, nil
}

// handleUpdateStockpile saves the Edit Stockpile dialog: the stockpile's
// name, where it counts, and what it's generated from, if anything.
func handleUpdateStockpile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	sess, _ := auth.CurrentSession(r)
	ctx := r.Context()
	id, _ := strconv.ParseInt(r.FormValue("stockpile_id"), 10, 64)
	list, err := db.ListStockpiles(ctx, sess.UserID)
	if err != nil {
		log.Printf("handleUpdateStockpile: %v", err)
		http.Error(w, "could not change the stockpile", http.StatusInternalServerError)
		return
	}
	i := slices.IndexFunc(list, func(s stockpile.Stockpile) bool { return s.StockpileId == id })
	if i < 0 {
		backToStockpiles(w, r, 0, "", "That stockpile no longer exists.")
		return
	}
	current := list[i]

	name := strings.TrimSpace(r.FormValue("name"))
	systemWide := r.FormValue("scope") == "system"
	placeID, _ := strconv.ParseInt(r.FormValue("structure_id"), 10, 64)
	systemID, _ := strconv.ParseInt(r.FormValue("system_id"), 10, 64)
	switch {
	case name == "":
		backToStockpiles(w, r, id, "", "Give the stockpile a name.")
		return
	case len([]rune(name)) > maxNameLength:
		backToStockpiles(w, r, id, "", fmt.Sprintf("Stockpile names can be up to %d characters.", maxNameLength))
		return
	case systemWide && systemID == 0:
		backToStockpiles(w, r, id, "", "Pick a solar system from the suggestions.")
		return
	case !systemWide && placeID == 0:
		backToStockpiles(w, r, id, "", "Pick a station or structure from the suggestions.")
		return
	}
	g, err := generationFromForm(r)
	var bad errBadGeneration
	if errors.As(err, &bad) {
		backToStockpiles(w, r, id, "", bad.Error())
		return
	}
	if g != nil && stockpile.LoopsBack(list, id, g.SourceID) {
		backToStockpiles(w, r, id, "", "A stockpile can't be generated from itself, or from one generated from it.")
		return
	}

	if name != current.Name {
		err = db.RenameStockpile(ctx, sess.UserID, id, name)
	}
	if err == nil && systemWide && (!current.SystemWide || current.System.ID != systemID) {
		err = db.MoveStockpileToSystem(ctx, sess.UserID, id, systemID)
	}
	if err == nil && !systemWide {
		var container *stockpile.Container
		container, err = pickedContainer(ctx, sess.UserID, placeID, r.FormValue("container"))
		if errors.Is(err, errNoSuchContainer) {
			backToStockpiles(w, r, id, "", "That container isn't at the station or structure any more. Pick another one.")
			return
		}
		if err == nil && (current.SystemWide || current.Place.LocationID != placeID ||
			containerValue(current.Container) != containerValue(container)) {
			err = db.MoveStockpile(ctx, sess.UserID, id, placeID, container)
		}
	}
	if err == nil {
		err = db.SetStockpileGeneration(ctx, sess.UserID, id, g)
	}
	if errors.Is(err, stockpile.ErrNotFound) {
		backToStockpiles(w, r, id, "", "That isn't a place or stockpile we know about. Pick one from the suggestions.")
		return
	}
	if err != nil {
		log.Printf("handleUpdateStockpile: %v", err)
		http.Error(w, "could not change the stockpile", http.StatusInternalServerError)
		return
	}
	backToStockpiles(w, r, id, "Saved "+name+".", "")
}

func containerValue(c *stockpile.Container) string {
	if c == nil {
		return ""
	}
	return c.Value()
}

// rigLabel describes a rig choice with its bonuses, e.g. "T2 rigs, null-sec
// (5.04% manufacturing, 2.64% reactions)".
func rigLabel(key string) string {
	rig, ok := stockpile.FindRig(key)
	if !ok || key == stockpile.RigNone {
		return "no rigs"
	}
	reactions := "no reactions"
	if rig.Reaction > 0 {
		reactions = strconv.FormatFloat(rig.Reaction, 'f', -1, 64) + "% reactions"
	}
	return fmt.Sprintf("%s (%s%% manufacturing, %s)", rig.Label,
		strconv.FormatFloat(rig.Manufacturing, 'f', -1, 64), reactions)
}
