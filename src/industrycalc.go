package main

import (
	"MeadowWorksTools/src/auth"
	"MeadowWorksTools/src/db"
	"MeadowWorksTools/src/industry"
	"MeadowWorksTools/src/places"
	"MeadowWorksTools/src/prices"
	"MeadowWorksTools/src/sde"
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/jackc/pgx/v5"
)

// The Industry Calculator works out what it costs to build any craftable
// blueprint: every step of its build chain down to what's bought,
// invention for Tech II and III, job costs in the structures the user
// picks (with their rigs and their system's cost index), hauling, taxes
// and what's left over. Like every page it reads only the database and the
// SDE; adjusted prices and cost indices come from the background refresh.

// Facility tax used until someone enters a structure's: 1% for player
// structures, 0.25% at NPC stations, whose tax is fixed.
const (
	DefaultStructureTax = 1.0
	NPCStationTax       = 0.25
	maxSavedNameLength  = 100
	maxPlaces           = 500
	maxRigs             = 3
	blueprintMatches    = 30
)

// sdeCatalog is the calculator's view of the SDE.
type sdeCatalog struct{}

func toIndustryRecipe(r sde.Recipe) industry.Recipe {
	return industry.Recipe{BlueprintID: r.BlueprintID, Product: r.Product, Units: r.Units, Reaction: r.Reaction,
		Materials: r.Materials, MetaGroupID: r.MetaGroupID}
}

func (sdeCatalog) Blueprint(id int64) (industry.Recipe, bool) {
	r, ok := sde.BlueprintRecipe(id)
	return toIndustryRecipe(r), ok
}

func (sdeCatalog) Maker(product int64) (industry.Recipe, bool) {
	r, ok := sde.RecipeFor(product)
	return toIndustryRecipe(r), ok
}

func (sdeCatalog) InventedFrom(id int64) []industry.InventionSource {
	var out []industry.InventionSource
	for _, s := range sde.InventedFrom(id) {
		src := industry.InventionSource{BlueprintID: s.BlueprintID, Name: sde.TypeName(s.BlueprintID), Relic: s.Relic,
			Probability: s.Probability, Runs: s.Runs, Materials: s.Materials}
		for _, skill := range s.Skills {
			if sde.IsEncryptionSkill(skill) {
				src.EncryptionSkill = skill
			} else {
				src.ScienceSkills = append(src.ScienceSkills, skill)
			}
		}
		out = append(out, src)
	}
	return out
}

func (sdeCatalog) Decryptor(id int64) (industry.Decryptor, bool) {
	for _, d := range decryptors() {
		if d.ID == id {
			return d, true
		}
	}
	return industry.Decryptor{}, false
}

func (sdeCatalog) Name(id int64) string {
	if name := sde.TypeName(id); name != "" {
		return name
	}
	return "Type " + strconv.FormatInt(id, 10)
}

func (sdeCatalog) Volume(id int64) float64             { return sde.HaulingVolume(id) }
func (sdeCatalog) Group(id int64) (int64, int64)       { return sde.GroupAndCategory(id) }
func (sdeCatalog) GroupName(groupID int64) string      { return sde.GroupName(groupID) }
func decryptorFrom(d sde.Decryptor) industry.Decryptor { return industry.Decryptor(d) }

func decryptors() []industry.Decryptor {
	var out []industry.Decryptor
	for _, d := range sde.Decryptors() {
		out = append(out, decryptorFrom(d))
	}
	return out
}

var (
	craftableOnce sync.Once
	craftable     []sde.Item
)

// craftableBlueprints lists the blueprints the calculator offers, worked
// out once the SDE has loaded.
func craftableBlueprints() ([]sde.Item, error) {
	if !sde.Loaded() {
		return nil, sde.ErrNotLoaded
	}
	craftableOnce.Do(func() { craftable = sde.Craftable() })
	return craftable, nil
}

// StructureRig is a rig on a structure, for the page.
type StructureRig struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// Where a structure's rigs come from.
const (
	RigsFromESI     = "esi"      // fitted, as its owner corporation's assets show
	RigsPersonal    = "personal" // the user's own, in place of the fitted ones
	RigsShared      = "shared"   // entered by hand, shared by everyone
	RigsNoneEntered = "none"
)

// StructureInfo is a station or structure as the calculator uses it.
type StructureInfo struct {
	places.Place
	Station    bool               `json:"station"`
	Band       string             `json:"band"` // security band
	Rigs       []StructureRig     `json:"rigs"`
	RigSource  string             `json:"rigSource"`
	FittedRigs []StructureRig     `json:"fittedRigs"` // what ESI shows, when it shows any
	Tax        float64            `json:"tax"`
	TaxSet     bool               `json:"taxSet"`
	CostIndex  map[string]float64 `json:"costIndex"`
	typeID     int64
	rigIDs     []int64
}

func rigList(ids []int64) []StructureRig {
	out := []StructureRig{}
	for _, id := range ids {
		out = append(out, StructureRig{ID: id, Name: sde.TypeName(id)})
	}
	return out
}

// loadStructures works out the rigs, tax, security and cost indices of the
// places, for the user.
func loadStructures(ctx context.Context, userID int64, ids []int64) (map[int64]*StructureInfo, error) {
	out := map[int64]*StructureInfo{}
	if len(ids) == 0 {
		return out, nil
	}
	found, err := db.LoadPlaces(ctx, ids)
	if err != nil {
		return nil, err
	}
	fitted, err := db.LoadFittedRigs(ctx, ids)
	if err != nil {
		return nil, err
	}
	personal, err := db.LoadUserStructureRigs(ctx, userID, ids)
	if err != nil {
		return nil, err
	}
	setups, err := db.LoadStructureSetups(ctx, ids)
	if err != nil {
		return nil, err
	}
	var systemIDs []int64
	for _, p := range found {
		if p.SystemID != 0 {
			systemIDs = append(systemIDs, p.SystemID)
		}
	}
	indices, err := db.LoadCostIndices(ctx, systemIDs)
	if err != nil {
		return nil, err
	}
	for id, p := range found {
		s := &StructureInfo{Place: p, Station: p.Kind == places.KindStation, CostIndex: indices[p.SystemID],
			RigSource: RigsNoneEntered, FittedRigs: []StructureRig{}}
		if s.CostIndex == nil {
			s.CostIndex = map[string]float64{}
		}
		if system, ok := sde.System(p.SystemID); ok {
			s.Band = sde.SecurityBand(system.Security, system.RegionID)
		}
		if typeID, ok := sde.TypeIDByName(p.TypeName); ok && sde.IsStructureType(typeID) {
			s.typeID = typeID
		}
		setup := setups[id]
		if !s.Station {
			var industryRigs []int64
			for _, rig := range fitted[id] {
				if sde.IsIndustryRig(rig) {
					industryRigs = append(industryRigs, rig)
				}
			}
			switch own, ok := personal[id]; {
			case len(fitted[id]) > 0 && ok:
				s.rigIDs, s.RigSource = own, RigsPersonal
			case len(fitted[id]) > 0:
				s.rigIDs, s.RigSource = industryRigs, RigsFromESI
			case len(setup.Rigs) > 0:
				s.rigIDs, s.RigSource = setup.Rigs, RigsShared
			}
			if len(fitted[id]) > 0 {
				s.FittedRigs = rigList(industryRigs)
			}
		}
		s.Rigs = rigList(s.rigIDs)
		s.Tax = DefaultStructureTax
		if s.Station {
			s.Tax = NPCStationTax
		}
		if setup.Tax != nil {
			s.Tax, s.TaxSet = *setup.Tax, true
		}
		out[id] = s
	}
	return out, nil
}

// facility turns a structure into what the calculation uses.
func (s *StructureInfo) facility() *industry.Facility {
	f := &industry.Facility{LocationID: s.LocationID, Name: s.Name, TaxPercent: s.Tax, CostIndex: s.CostIndex}
	if s.Band == "" {
		return f
	}
	for _, b := range sde.StructureBonuses(s.typeID, s.rigIDs, s.Band) {
		bonus := industry.Bonus{Activity: b.Activity, Kind: b.Kind, Multiplier: b.Multiplier}
		if b.Filter != nil {
			bonus.Applies = b.Applies
		}
		f.Bonuses = append(f.Bonuses, bonus)
	}
	return f
}

func loadIndustrySettings(ctx context.Context, userID int64) (industry.Settings, error) {
	settings := industry.DefaultSettings()
	saved, err := db.LoadIndustrySettings(ctx, userID)
	if err != nil || saved == nil {
		return settings, err
	}
	err = json.Unmarshal(saved, &settings)
	return settings, err
}

// facilityChoice is the structure chosen for a kind of job: the
// calculation's own choice, then the user's, then the default for its
// activity, the calculation's then the user's.
func facilityChoice(key string, plan industry.Plan, settings industry.Settings) int64 {
	activity, _, _ := strings.Cut(key, ":")
	for _, k := range []string{key, activity} {
		if id, ok := plan.Facilities[k]; ok {
			return id
		}
		if id, ok := settings.Facilities[k]; ok {
			return id
		}
	}
	return 0
}

// industryState is everything the page needs on opening.
type industryState struct {
	Settings     industry.Settings     `json:"settings"`
	Decryptors   []industry.Decryptor  `json:"decryptors"`
	Calculations []db.SavedCalculation `json:"calculations"`
	Structures   []*StructureInfo      `json:"structures"`
	Rigs         []sde.IndustryRig     `json:"rigs"`
	Defaults     map[string]any        `json:"defaults"`
}

func renderIndustry(w http.ResponseWriter, r *http.Request) {
	sess, _ := auth.CurrentSession(r)
	data := struct{ CharacterName string }{sess.CharacterName}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := tmpl.ExecuteTemplate(w, "industry.html", data); err != nil {
		log.Printf("renderIndustry: %v", err)
	}
}

// handleIndustryState returns, as JSON, the user's settings, saved
// calculations, known structures and the rig and decryptor lists.
func handleIndustryState(w http.ResponseWriter, r *http.Request) {
	sess, _ := auth.CurrentSession(r)
	ctx := r.Context()
	state := industryState{Decryptors: decryptors(), Rigs: sde.IndustryRigs(), Structures: []*StructureInfo{},
		Defaults: map[string]any{"structureTax": DefaultStructureTax, "stationTax": NPCStationTax,
			"haulingRate": industry.DefaultHaulingRate, "skillLevel": industry.DefaultSkillLevel}}
	var err error
	if state.Settings, err = loadIndustrySettings(ctx, sess.UserID); err != nil {
		serverError(w, "handleIndustryState", err)
		return
	}
	if state.Calculations, err = db.ListCalculations(ctx, sess.UserID); err != nil {
		serverError(w, "handleIndustryState", err)
		return
	}
	if state.Structures, err = knownStructures(ctx, sess.UserID, state.Settings); err != nil {
		serverError(w, "handleIndustryState", err)
		return
	}
	writeJSON(w, state)
}

// knownStructures lists the stations and structures the user's characters
// and corporations have something at, plus any they picked before.
func knownStructures(ctx context.Context, userID int64, settings industry.Settings) ([]*StructureInfo, error) {
	owners, err := userOwners(ctx, userID)
	if err != nil {
		return nil, err
	}
	list, err := db.ListOwnerPlaces(ctx, owners, maxPlaces)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for _, p := range list {
		ids = append(ids, p.LocationID)
	}
	for _, id := range settings.Facilities {
		if id != 0 && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	infos, err := loadStructures(ctx, userID, ids)
	if err != nil {
		return nil, err
	}
	out := make([]*StructureInfo, 0, len(infos))
	for _, s := range infos {
		out = append(out, s)
	}
	slices.SortFunc(out, func(a, b *StructureInfo) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return out, nil
}

func serverError(w http.ResponseWriter, where string, err error) {
	log.Printf("%s: %v", where, err)
	if errors.Is(err, sde.ErrNotLoaded) {
		http.Error(w, "EVE's static data is still loading; try again in a minute", http.StatusServiceUnavailable)
		return
	}
	http.Error(w, "something went wrong; see the server log", http.StatusInternalServerError)
}

func readJSONBody(w http.ResponseWriter, r *http.Request, v any) bool {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return false
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(v); err != nil {
		http.Error(w, "bad request: "+err.Error(), http.StatusBadRequest)
		return false
	}
	return true
}

// handleIndustryBlueprints returns, as JSON, the craftable blueprints
// whose name contains ?q=, for the blueprint picker.
func handleIndustryBlueprints(w http.ResponseWriter, r *http.Request) {
	list, err := craftableBlueprints()
	if err != nil {
		serverError(w, "handleIndustryBlueprints", err)
		return
	}
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	type match struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
		rank int
	}
	found := []match{}
	for _, item := range list {
		name := strings.ToLower(item.Name)
		i := strings.Index(name, q)
		if q == "" || i < 0 {
			continue
		}
		rank := 2
		if i == 0 {
			rank = 0
		} else if strings.Contains(name, " "+q) {
			rank = 1
		}
		found = append(found, match{ID: item.ID, Name: item.Name, rank: rank})
	}
	slices.SortStableFunc(found, func(a, b match) int {
		if a.rank != b.rank {
			return a.rank - b.rank
		}
		return len(a.Name) - len(b.Name)
	})
	writeJSON(w, found[:min(len(found), blueprintMatches)])
}

// handleIndustryCalculate works out the plan in the body, as JSON.
func handleIndustryCalculate(w http.ResponseWriter, r *http.Request) {
	var plan industry.Plan
	if !readJSONBody(w, r, &plan) {
		return
	}
	sess, _ := auth.CurrentSession(r)
	ctx := r.Context()
	if !sde.Loaded() {
		serverError(w, "handleIndustryCalculate", sde.ErrNotLoaded)
		return
	}
	settings, err := loadIndustrySettings(ctx, sess.UserID)
	if err != nil {
		serverError(w, "handleIndustryCalculate", err)
		return
	}
	cat := sdeCatalog{}
	decs := decryptors()
	typeIDs := industry.TypesInvolved(plan, cat, decs)
	p := industry.Prices{Buy: map[int64]float64{}}
	if p.Sell, err = db.LoadLatestJitaPrices(ctx, typeIDs); err != nil {
		serverError(w, "handleIndustryCalculate", err)
		return
	}
	markets, err := db.LoadLatestMarketPrices(ctx, typeIDs)
	if err != nil {
		serverError(w, "handleIndustryCalculate", err)
		return
	}
	for typeID, mp := range markets[prices.MarketJita] {
		if mp.HasBuy {
			p.Buy[typeID] = mp.Buy
		}
	}
	if p.Adjusted, err = db.LoadAdjustedPrices(ctx, typeIDs); err != nil {
		serverError(w, "handleIndustryCalculate", err)
		return
	}

	var ids []int64
	for _, m := range []map[string]int64{plan.Facilities, settings.Facilities} {
		for _, id := range m {
			if id != 0 && !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
	}
	structures, err := loadStructures(ctx, sess.UserID, ids)
	if err != nil {
		serverError(w, "handleIndustryCalculate", err)
		return
	}
	built := map[int64]*industry.Facility{}
	facilities := func(key string) *industry.Facility {
		id := facilityChoice(key, plan, settings)
		s, ok := structures[id]
		if !ok {
			return nil
		}
		if built[id] == nil {
			built[id] = s.facility()
		}
		return built[id]
	}
	result, err := industry.Calculate(plan, settings, cat, facilities, p)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if len(p.Adjusted) == 0 {
		result.Warnings = append(result.Warnings,
			"CCP's adjusted prices aren't saved yet, so job costs are 0 until the next refresh.")
	}
	writeJSON(w, result)
}

// handleIndustrySettings saves the user's settings from the body.
func handleIndustrySettings(w http.ResponseWriter, r *http.Request) {
	var settings industry.Settings
	if !readJSONBody(w, r, &settings) {
		return
	}
	sess, _ := auth.CurrentSession(r)
	for _, v := range []*float64{&settings.HaulingRate, &settings.ExportRate, &settings.SalesTax, &settings.BrokerFee} {
		*v = max(*v, 0)
	}
	settings.SalesTax, settings.BrokerFee = min(settings.SalesTax, 100), min(settings.BrokerFee, 100)
	encoded, _ := json.Marshal(settings)
	if err := db.SaveIndustrySettings(r.Context(), sess.UserID, encoded); err != nil {
		serverError(w, "handleIndustrySettings", err)
		return
	}
	writeJSON(w, settings)
}

// handleIndustryStructure saves a structure's rigs or tax from the body.
// Rigs of a structure whose fitted rigs ESI shows are the user's own;
// otherwise they're shared with everyone, as the tax always is.
func handleIndustryStructure(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID        int64    `json:"id"`
		Rigs      *[]int64 `json:"rigs"`
		Tax       *float64 `json:"tax"`
		ResetRigs bool     `json:"resetRigs"`
	}
	if !readJSONBody(w, r, &body) {
		return
	}
	sess, _ := auth.CurrentSession(r)
	ctx := r.Context()
	infos, err := loadStructures(ctx, sess.UserID, []int64{body.ID})
	if err != nil {
		serverError(w, "handleIndustryStructure", err)
		return
	}
	s, ok := infos[body.ID]
	if !ok {
		http.Error(w, "unknown station or structure", http.StatusNotFound)
		return
	}
	if body.Tax != nil {
		if *body.Tax < 0 || *body.Tax > 100 {
			http.Error(w, "the tax must be 0-100%", http.StatusBadRequest)
			return
		}
		if err := db.SaveStructureTax(ctx, body.ID, *body.Tax, sess.UserID); err != nil {
			serverError(w, "handleIndustryStructure", err)
			return
		}
	}
	fitted := len(s.FittedRigs) > 0 || s.RigSource == RigsFromESI || s.RigSource == RigsPersonal
	switch {
	case body.ResetRigs:
		err = db.DeleteUserStructureRigs(ctx, sess.UserID, body.ID)
	case body.Rigs != nil:
		rigs := *body.Rigs
		if s.Station {
			http.Error(w, "NPC stations have no rigs", http.StatusBadRequest)
			return
		}
		if len(rigs) > maxRigs {
			http.Error(w, "a structure has at most 3 rigs", http.StatusBadRequest)
			return
		}
		for _, rig := range rigs {
			if !sde.IsIndustryRig(rig) {
				http.Error(w, "not an industry rig", http.StatusBadRequest)
				return
			}
		}
		if fitted {
			err = db.SaveUserStructureRigs(ctx, sess.UserID, body.ID, rigs)
		} else {
			err = db.SaveStructureRigs(ctx, body.ID, rigs, sess.UserID)
		}
	}
	if err != nil {
		serverError(w, "handleIndustryStructure", err)
		return
	}
	infos, err = loadStructures(ctx, sess.UserID, []int64{body.ID})
	if err != nil {
		serverError(w, "handleIndustryStructure", err)
		return
	}
	writeJSON(w, infos[body.ID])
}

// handleIndustrySave saves the plan in the body under its name.
func handleIndustrySave(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string        `json:"name"`
		Plan industry.Plan `json:"plan"`
	}
	if !readJSONBody(w, r, &body) {
		return
	}
	body.Name = strings.TrimSpace(body.Name)
	if body.Name == "" || len([]rune(body.Name)) > maxSavedNameLength {
		http.Error(w, "give it a name of up to 100 characters", http.StatusBadRequest)
		return
	}
	sess, _ := auth.CurrentSession(r)
	encoded, _ := json.Marshal(body.Plan)
	id, err := db.SaveCalculation(r.Context(), sess.UserID, body.Name, encoded)
	if err != nil {
		serverError(w, "handleIndustrySave", err)
		return
	}
	list, err := db.ListCalculations(r.Context(), sess.UserID)
	if err != nil {
		serverError(w, "handleIndustrySave", err)
		return
	}
	writeJSON(w, map[string]any{"id": id, "calculations": list})
}

// handleIndustryLoad returns a saved calculation, ?id=.
func handleIndustryLoad(w http.ResponseWriter, r *http.Request) {
	sess, _ := auth.CurrentSession(r)
	id, _ := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
	name, plan, err := db.LoadCalculation(r.Context(), sess.UserID, id)
	if errors.Is(err, pgx.ErrNoRows) {
		http.Error(w, "no such saved calculation", http.StatusNotFound)
		return
	}
	if err != nil {
		serverError(w, "handleIndustryLoad", err)
		return
	}
	writeJSON(w, map[string]any{"id": id, "name": name, "plan": json.RawMessage(plan)})
}

// handleIndustryDelete deletes a saved calculation.
func handleIndustryDelete(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID int64 `json:"id"`
	}
	if !readJSONBody(w, r, &body) {
		return
	}
	sess, _ := auth.CurrentSession(r)
	if err := db.DeleteCalculation(r.Context(), sess.UserID, body.ID); err != nil {
		serverError(w, "handleIndustryDelete", err)
		return
	}
	list, err := db.ListCalculations(r.Context(), sess.UserID)
	if err != nil {
		serverError(w, "handleIndustryDelete", err)
		return
	}
	writeJSON(w, map[string]any{"calculations": list})
}
