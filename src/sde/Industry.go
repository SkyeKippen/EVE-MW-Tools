package sde

import (
	"encoding/json"
	"errors"
	"io"
	"sort"
	"strings"
)

// The SDE files the industry calculator needs beyond blueprints: dogma
// attributes (structure and rig bonuses, decryptors), which structures and
// rigs change which industry activities for which items, and each solar
// system's security.
const (
	TypeDogmaPath         = "data/sde/typeDogma.jsonl"
	IndustryModifiersPath = "data/sde/industryModifierSources.jsonl"
	IndustryFiltersPath   = "data/sde/industryTargetFilters.jsonl"
	SolarSystemsPath      = "data/sde/mapSolarSystems.jsonl"
)

// Dogma attributes the calculator reads.
const (
	attrStructureMaterial = 2600 // strEngMatBonus, a multiplier on an engineering complex
	attrStructureCost     = 2601 // strEngCostBonus, a multiplier
	attrRigMaterial       = 2594 // attributeEngRigMatBonus, percent (negative is less)
	attrRigCost           = 2595 // attributeEngRigCostBonus, percent
	attrThukkerMaterial   = 2653 // attributeThukkerEngRigMatBonus, percent, for capital components
	attrReactorMaterial   = 2714 // RefRigMatBonus, percent
	attrHighSec           = 2355 // hiSecModifier, default 1
	attrLowSec            = 2356 // lowSecModifier, default 1
	attrNullSec           = 2357 // nullSecModifier, default 1
	attrNoHighSec         = 1970 // disallowInHighSec
	attrDecryptorChance   = 1112 // inventionPropabilityMultiplier
	attrDecryptorME       = 1113 // inventionMEModifier
	attrDecryptorTE       = 1114 // inventionTEModifier
	attrDecryptorRuns     = 1124 // inventionMaxRunModifier
)

// dogmaKept are the attributes kept from typeDogma.jsonl; the rest of that
// file isn't needed.
var dogmaKept = map[int64]bool{
	attrStructureMaterial: true, attrStructureCost: true, attrRigMaterial: true, attrRigCost: true,
	attrThukkerMaterial: true, attrReactorMaterial: true, attrHighSec: true, attrLowSec: true,
	attrNullSec: true, attrNoHighSec: true, attrDecryptorChance: true, attrDecryptorME: true,
	attrDecryptorTE: true, attrDecryptorRuns: true,
}

// Filters whose items are capital components, which Thukker rigs give
// their bigger bonus to.
var capitalComponentFilters = map[int64]bool{13: true, 15: true}

const (
	decryptorGroupID         = 1304
	structureCategoryID      = 65
	structureModuleCategory  = 66
	wormholeRegionsFrom      = 11000000
	inventionSkillEncryption = "Encryption Methods"
)

// IndustryModifier is one way a structure or rig changes an industry
// activity, as the SDE lists it: Kind is material, cost or time, and
// FilterID, when not 0, limits it to the items of that target filter.
type IndustryModifier struct {
	Activity    string
	Kind        string
	AttributeID int64
	FilterID    int64
}

// TargetFilter is a set of items a rig works on, e.g. "Components".
type TargetFilter struct {
	Name       string
	Categories map[int64]bool
	Groups     map[int64]bool
}

// SolarSystem is a system's name, region and true security status.
type SolarSystem struct {
	Name     string
	RegionID int64
	Security float64
}

type industryData struct {
	dogma        map[int64]map[int64]float64 // type ID to kept attribute to value
	modifiers    map[int64][]IndustryModifier
	filters      map[int64]TargetFilter
	systems      map[int64]SolarSystem
	inventedFrom map[int64][]InventionSource // invented blueprint to what invents it
	packaged     map[int64]float64
	skillNames   map[int64]string
}

func (data *sdeData) loadIndustry(types map[int64]TypeInfo) error {
	var err error
	ind := industryData{}
	if ind.dogma, err = parseFile(TypeDogmaPath, ParseTypeDogma); err != nil {
		return err
	}
	if ind.modifiers, err = parseFile(IndustryModifiersPath, ParseIndustryModifiers); err != nil {
		return err
	}
	if ind.filters, err = parseFile(IndustryFiltersPath, ParseTargetFilters); err != nil {
		return err
	}
	if ind.systems, err = parseFile(SolarSystemsPath, ParseSolarSystems); err != nil {
		return err
	}
	ind.packaged = map[int64]float64{}
	ind.skillNames = map[int64]string{}
	for typeID, info := range types {
		if info.PackagedVolume != nil {
			ind.packaged[typeID] = *info.PackagedVolume
		}
	}
	ind.inventedFrom = inventionSources(data.blueprints, func(id int64) bool { return types[id].Published })
	for _, sources := range ind.inventedFrom {
		for _, s := range sources {
			for _, skill := range s.Skills {
				ind.skillNames[skill] = types[skill].Name
			}
		}
	}
	data.industry = ind
	return nil
}

// InventionSource is a blueprint that invents (or, for an ancient relic,
// reverse engineers) into another: what one attempt takes, its base
// chance and how many runs a success gives.
type InventionSource struct {
	BlueprintID int64 // the T1 blueprint copied for each attempt, or the relic
	Relic       bool  // an ancient relic, used up by each attempt, not copied
	Probability float64
	Runs        int64
	Materials   map[int64]int64
	Skills      []int64
}

// inventionSources indexes, for each invented blueprint, the published
// blueprints and relics that make it, sorted by ID so the choice is stable.
func inventionSources(blueprints map[int64]Blueprint, published func(int64) bool) map[int64][]InventionSource {
	out := map[int64][]InventionSource{}
	for id, b := range blueprints {
		if b.Invention == nil || !published(id) {
			continue
		}
		relic := b.Manufacturing == nil && b.Reaction == nil
		for _, p := range b.Invention.Products {
			out[p.BlueprintID] = append(out[p.BlueprintID], InventionSource{BlueprintID: id, Relic: relic,
				Probability: p.Probability, Runs: p.Runs, Materials: b.Invention.Materials, Skills: b.Invention.Skills})
		}
	}
	for _, list := range out {
		sort.Slice(list, func(i, j int) bool { return list[i].BlueprintID < list[j].BlueprintID })
	}
	return out
}

// ParseTypeDogma reads typeDogma.jsonl, keeping only the attributes the
// calculator uses: one line per type, {"_key": typeID, "dogmaAttributes":
// [{"attributeID": ..., "value": ...}]}.
func ParseTypeDogma(r io.Reader) (map[int64]map[int64]float64, error) {
	loaded := map[int64]map[int64]float64{}
	err := eachLine(r, func(line []byte) error {
		var entry struct {
			Key        int64 `json:"_key"`
			Attributes []struct {
				ID    int64   `json:"attributeID"`
				Value float64 `json:"value"`
			} `json:"dogmaAttributes"`
		}
		if err := json.Unmarshal(line, &entry); err != nil {
			return err
		}
		for _, a := range entry.Attributes {
			if !dogmaKept[a.ID] {
				continue
			}
			if loaded[entry.Key] == nil {
				loaded[entry.Key] = map[int64]float64{}
			}
			loaded[entry.Key][a.ID] = a.Value
		}
		return nil
	})
	if err == nil && len(loaded) == 0 {
		err = errors.New("no type dogma found")
	}
	return loaded, err
}

// ParseIndustryModifiers reads industryModifierSources.jsonl: one line per
// structure or rig type, {"_key": typeID, "<activity>": {"<kind>":
// [{"dogmaAttributeID": ..., "filterID": ...}]}}.
func ParseIndustryModifiers(r io.Reader) (map[int64][]IndustryModifier, error) {
	loaded := map[int64][]IndustryModifier{}
	err := eachLine(r, func(line []byte) error {
		var entry map[string]json.RawMessage
		if err := json.Unmarshal(line, &entry); err != nil {
			return err
		}
		var key int64
		if err := json.Unmarshal(entry["_key"], &key); err != nil {
			return err
		}
		for activity, raw := range entry {
			if activity == "_key" {
				continue
			}
			var kinds map[string][]struct {
				AttributeID int64 `json:"dogmaAttributeID"`
				FilterID    int64 `json:"filterID"`
			}
			if err := json.Unmarshal(raw, &kinds); err != nil {
				return err
			}
			for kind, list := range kinds {
				for _, m := range list {
					loaded[key] = append(loaded[key], IndustryModifier{Activity: activity, Kind: kind,
						AttributeID: m.AttributeID, FilterID: m.FilterID})
				}
			}
		}
		return nil
	})
	if err == nil && len(loaded) == 0 {
		err = errors.New("no industry modifiers found")
	}
	return loaded, err
}

// ParseTargetFilters reads industryTargetFilters.jsonl: one line per
// filter, {"_key": filterID, "name": ..., "categoryIDs": [...],
// "groupIDs": [...]}.
func ParseTargetFilters(r io.Reader) (map[int64]TargetFilter, error) {
	loaded := map[int64]TargetFilter{}
	err := eachLine(r, func(line []byte) error {
		var entry struct {
			Key        int64   `json:"_key"`
			Name       string  `json:"name"`
			Categories []int64 `json:"categoryIDs"`
			Groups     []int64 `json:"groupIDs"`
		}
		if err := json.Unmarshal(line, &entry); err != nil {
			return err
		}
		f := TargetFilter{Name: entry.Name, Categories: map[int64]bool{}, Groups: map[int64]bool{}}
		for _, c := range entry.Categories {
			f.Categories[c] = true
		}
		for _, g := range entry.Groups {
			f.Groups[g] = true
		}
		loaded[entry.Key] = f
		return nil
	})
	if err == nil && len(loaded) == 0 {
		err = errors.New("no industry target filters found")
	}
	return loaded, err
}

// ParseSolarSystems reads mapSolarSystems.jsonl: one line per system,
// {"_key": systemID, "name": {"en": ...}, "regionID": ...,
// "securityStatus": ...}.
func ParseSolarSystems(r io.Reader) (map[int64]SolarSystem, error) {
	loaded := map[int64]SolarSystem{}
	err := eachLine(r, func(line []byte) error {
		var entry struct {
			Key      int64             `json:"_key"`
			Name     map[string]string `json:"name"`
			RegionID int64             `json:"regionID"`
			Security float64           `json:"securityStatus"`
		}
		if err := json.Unmarshal(line, &entry); err != nil {
			return err
		}
		loaded[entry.Key] = SolarSystem{Name: entry.Name["en"], RegionID: entry.RegionID, Security: entry.Security}
		return nil
	})
	if err == nil && len(loaded) == 0 {
		err = errors.New("no solar systems found")
	}
	return loaded, err
}

// Security bands, which set how strong rigs are.
const (
	HighSec = "high"
	LowSec  = "low"
	NullSec = "null" // null-sec, J-space and Pochven
)

// SecurityBand is the band of a system with that true security status in
// that region. As in game, anything above 0.0 rounds up to at least 0.1, so
// is low-sec, and 0.45 and up rounds to high-sec.
func SecurityBand(security float64, regionID int64) string {
	switch {
	case regionID >= wormholeRegionsFrom || security <= 0:
		return NullSec
	case security >= 0.45:
		return HighSec
	}
	return LowSec
}

// System returns a solar system, and false when the SDE doesn't know it.
func System(systemID int64) (SolarSystem, bool) {
	mu.Lock()
	defer mu.Unlock()
	s, ok := loaded.industry.systems[systemID]
	return s, ok
}

// Bonus is how much a structure or rig changes an activity: Multiplier
// times the job's materials or cost, for items matching Filter (nil means
// every item).
type Bonus struct {
	SourceID   int64 // the structure or rig type
	Activity   string
	Kind       string // material or cost
	Multiplier float64
	Filter     *TargetFilter
}

// Applies reports whether the bonus works on items of that group and
// category.
func (b Bonus) Applies(groupID, categoryID int64) bool {
	return b.Filter == nil || b.Filter.Groups[groupID] || b.Filter.Categories[categoryID]
}

// StructureBonuses lists the material and cost bonuses a structure of that
// type with those rigs gets in a system of that security band. Time bonuses
// are left out, since the calculator doesn't work out time.
func StructureBonuses(structureTypeID int64, rigs []int64, band string) []Bonus {
	mu.Lock()
	defer mu.Unlock()
	return loaded.industry.bonuses(loaded.typeGroups, loaded.groups, structureTypeID, rigs, band)
}

func (ind industryData) bonuses(typeGroups map[int64]int64, groups map[int64]Group, structureTypeID int64,
	rigs []int64, band string) []Bonus {
	var out []Bonus
	add := func(typeID int64, isStructure bool) {
		attrs := ind.dogma[typeID]
		value := func(id, fallback int64) float64 {
			if v, ok := attrs[id]; ok {
				return v
			}
			if v, ok := attrs[fallback]; ok {
				return v
			}
			return 0
		}
		for _, m := range ind.modifiers[typeID] {
			if m.Kind != "material" && m.Kind != "cost" {
				continue
			}
			var multiplier float64
			if isStructure {
				v, ok := attrs[m.AttributeID]
				if !ok {
					continue
				}
				multiplier = v
			} else {
				var percent float64
				switch {
				case m.Kind == "cost":
					percent = value(attrRigCost, 0)
				case m.Activity == "reaction":
					percent = value(attrReactorMaterial, 0)
				case capitalComponentFilters[m.FilterID]:
					percent = value(attrThukkerMaterial, attrRigMaterial)
				default:
					percent = value(attrRigMaterial, 0)
				}
				multiplier = 1 + percent*ind.securityModifier(typeID, band)/100
			}
			if multiplier == 1 || multiplier <= 0 {
				continue
			}
			b := Bonus{SourceID: typeID, Activity: m.Activity, Kind: m.Kind, Multiplier: multiplier}
			if m.FilterID != 0 {
				f, ok := ind.filters[m.FilterID]
				if !ok {
					continue
				}
				b.Filter = &f
			}
			out = append(out, b)
		}
	}
	if structureTypeID != 0 {
		add(structureTypeID, true)
	}
	for _, rig := range rigs {
		add(rig, false)
	}
	return out
}

// securityModifier is how much a rig's bonus is multiplied by in a band.
func (ind industryData) securityModifier(rigID int64, band string) float64 {
	attrs := ind.dogma[rigID]
	attr := attrNullSec
	switch band {
	case HighSec:
		if attrs[attrNoHighSec] != 0 {
			return 0
		}
		attr = attrHighSec
	case LowSec:
		attr = attrLowSec
	}
	if v, ok := attrs[int64(attr)]; ok {
		return v
	}
	return 1
}

// IndustryRig is a rig that changes industry jobs.
type IndustryRig struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Size string `json:"size"` // M, L or XL, from the name; "" for others
}

// IndustryRigs lists the published structure rigs that change the
// materials or cost of industry jobs, by name.
func IndustryRigs() []IndustryRig {
	mu.Lock()
	defer mu.Unlock()
	var out []IndustryRig
	for typeID, mods := range loaded.industry.modifiers {
		item, ok := loaded.items[typeID]
		if !ok || loaded.groups[loaded.typeGroups[typeID]].CategoryID != structureModuleCategory {
			continue
		}
		useful := false
		for _, m := range mods {
			useful = useful || m.Kind == "material" || m.Kind == "cost"
		}
		if !useful {
			continue
		}
		size := ""
		for _, s := range []string{"M", "L", "XL"} {
			if strings.HasPrefix(item.Name, "Standup "+s+"-Set ") {
				size = s
			}
		}
		out = append(out, IndustryRig{ID: typeID, Name: item.Name, Size: size})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// IsIndustryRig reports whether the type is a rig IndustryRigs lists.
func IsIndustryRig(typeID int64) bool {
	mu.Lock()
	defer mu.Unlock()
	_, ok := loaded.industry.modifiers[typeID]
	return ok && loaded.groups[loaded.typeGroups[typeID]].CategoryID == structureModuleCategory
}

// Decryptor is an item that changes an invention's chance and the copy it
// makes.
type Decryptor struct {
	ID          int64   `json:"id"`
	Name        string  `json:"name"`
	Probability float64 `json:"probability"` // multiplies the chance
	ME          int64   `json:"me"`
	TE          int64   `json:"te"`
	Runs        int64   `json:"runs"`
}

// Decryptors lists the published decryptors by name.
func Decryptors() []Decryptor {
	mu.Lock()
	defer mu.Unlock()
	var out []Decryptor
	for typeID, group := range loaded.typeGroups {
		item, ok := loaded.items[typeID]
		if group != decryptorGroupID || !ok {
			continue
		}
		a := loaded.industry.dogma[typeID]
		out = append(out, Decryptor{ID: typeID, Name: item.Name, Probability: a[attrDecryptorChance],
			ME: int64(a[attrDecryptorME]), TE: int64(a[attrDecryptorTE]), Runs: int64(a[attrDecryptorRuns])})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// InventedFrom lists what invents or reverse engineers into the blueprint,
// or nothing when it can't be invented.
func InventedFrom(blueprintID int64) []InventionSource {
	mu.Lock()
	defer mu.Unlock()
	return loaded.industry.inventedFrom[blueprintID]
}

// IsEncryptionSkill reports whether an invention skill is an encryption
// methods skill, which counts for less than the two science skills.
func IsEncryptionSkill(skillID int64) bool {
	mu.Lock()
	defer mu.Unlock()
	return strings.HasSuffix(loaded.industry.skillNames[skillID], inventionSkillEncryption)
}

// HaulingVolume is the m3 one unit takes in a hauler: its packaged volume
// where it has one, e.g. ships, otherwise its volume.
func HaulingVolume(typeID int64) float64 {
	mu.Lock()
	defer mu.Unlock()
	if v, ok := loaded.industry.packaged[typeID]; ok {
		return v
	}
	return loaded.volumes[typeID]
}

// GroupAndCategory returns a type's group and category IDs.
func GroupAndCategory(typeID int64) (groupID, categoryID int64) {
	mu.Lock()
	defer mu.Unlock()
	groupID = loaded.typeGroups[typeID]
	return groupID, loaded.groups[groupID].CategoryID
}

// GroupName returns a group's name, e.g. "Construction Components".
func GroupName(groupID int64) string {
	mu.Lock()
	defer mu.Unlock()
	return loaded.groups[groupID].Name
}

// MetaGroup returns a type's meta group, e.g. 2 for Tech II; 0 for none.
func MetaGroup(typeID int64) int64 {
	mu.Lock()
	defer mu.Unlock()
	return loaded.metaGroups[typeID]
}

// IsStructureType reports whether the type is an Upwell structure, e.g.
// a Raitaru.
func IsStructureType(typeID int64) bool {
	mu.Lock()
	defer mu.Unlock()
	return loaded.groups[loaded.typeGroups[typeID]].CategoryID == structureCategoryID
}

// Craftable lists the published blueprints and reaction formulas the
// industry calculator offers: ones that make a published item that can be
// traded, and, for Tech II and Tech III, only ones that can be invented or
// reverse engineered, since their originals can't be had.
func Craftable() []Item {
	mu.Lock()
	defer mu.Unlock()
	var out []Item
	for _, item := range loaded.sorted {
		if !item.IsBlueprint {
			continue
		}
		recipe, ok := loaded.recipeOf(item.ID)
		if !ok || !loaded.onMarket[recipe.Product] {
			continue
		}
		switch recipe.MetaGroupID {
		case 2, 14:
			if len(loaded.industry.inventedFrom[item.ID]) == 0 {
				continue
			}
		}
		out = append(out, *item)
	}
	return out
}
