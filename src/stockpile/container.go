package stockpile

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Container kinds, stored in stockpiles.container_kind. A stockpile at a
// place can be narrowed to one container there.
const (
	ContainerCan      = "can"      // a station container or other cargo container, by item ID
	ContainerDivision = "division" // one of a corporation's seven hangar divisions
	ContainerHangar   = "hangar"   // a character's personal hangar
)

// Container is the one container a stockpile counts, inside its place.
type Container struct {
	Kind     string `json:"kind"`
	OwnerID  int64  `json:"ownerId"`            // the character or corporation it belongs to
	ItemID   int64  `json:"itemId,omitempty"`   // ContainerCan
	Division int    `json:"division,omitempty"` // ContainerDivision, 1 to 7
	// Label names it, e.g. "Fuel Can in Skye's hangar". The page fills it
	// in from the saved names, or keeps the label saved when it was picked.
	Label string `json:"label"`
	// Missing is true when the container isn't at the stockpile's place in
	// the saved assets any more, so nothing is counted.
	Missing bool `json:"-"`
}

// Value is the container as a form value: "can:<owner>:<item>",
// "division:<owner>:<n>" or "hangar:<owner>".
func (c Container) Value() string {
	switch c.Kind {
	case ContainerCan:
		return fmt.Sprintf("%s:%d:%d", c.Kind, c.OwnerID, c.ItemID)
	case ContainerDivision:
		return fmt.Sprintf("%s:%d:%d", c.Kind, c.OwnerID, c.Division)
	}
	return fmt.Sprintf("%s:%d", c.Kind, c.OwnerID)
}

// ParseContainer reads a Value back. It's false for anything else.
func ParseContainer(value string) (Container, bool) {
	parts := strings.Split(value, ":")
	nums := make([]int64, len(parts)-1)
	for i, part := range parts[1:] {
		n, err := strconv.ParseInt(part, 10, 64)
		if err != nil || n <= 0 {
			return Container{}, false
		}
		nums[i] = n
	}
	switch {
	case parts[0] == ContainerCan && len(nums) == 2:
		return Container{Kind: ContainerCan, OwnerID: nums[0], ItemID: nums[1]}, true
	case parts[0] == ContainerDivision && len(nums) == 2 && nums[1] <= Divisions:
		return Container{Kind: ContainerDivision, OwnerID: nums[0], Division: int(nums[1])}, true
	case parts[0] == ContainerHangar && len(nums) == 1:
		return Container{Kind: ContainerHangar, OwnerID: nums[0]}, true
	}
	return Container{}, false
}

// Divisions is how many hangar divisions a corporation has.
const Divisions = 7

// Asset is one saved item at a place, as much as containers need.
type Asset struct {
	OwnerID    int64
	ItemID     int64
	TypeID     int64
	Quantity   int64
	LocationID int64
	Flag       string
	Singleton  bool
}

// Blueprint is one saved blueprint at a place.
type Blueprint struct {
	OwnerID    int64
	ItemID     int64
	TypeID     int64
	LocationID int64
	Quantity   int64 // -1 an original, -2 a copy, above 0 a stack of originals
	Runs       int64
}

// Owner is one of the user's characters or corporations, with the names
// containers are labelled with.
type Owner struct {
	ID          int64
	Name        string
	Corporation bool
	Divisions   []string // a corporation's hangar division names, 1 to 7; "" for a default name
}

// Names labels containers: owners by ID, the names players gave their cans
// by item ID, and type names, for cans still named after their type.
type Names struct {
	Owners   map[int64]Owner
	Assets   map[int64]string
	TypeName func(typeID int64) string
}

// divisionFlag is the location flag of items in a corporation hangar
// division.
func divisionFlag(division int) string {
	return fmt.Sprintf("CorpSAG%d", division)
}

func divisionOf(flag string) int {
	if n, ok := strings.CutPrefix(flag, "CorpSAG"); ok {
		if d, err := strconv.Atoi(n); err == nil && d >= 1 && d <= Divisions {
			return d
		}
	}
	return 0
}

// ownerName is the owner's name, or a stand-in for one not linked any more.
func (n Names) ownerName(id int64) string {
	if o, ok := n.Owners[id]; ok && o.Name != "" {
		return o.Name
	}
	return "Unknown"
}

// HangarLabel names a character's personal hangar.
func (n Names) HangarLabel(ownerID int64) string {
	return n.ownerName(ownerID) + "'s hangar"
}

// DivisionLabel names a corporation hangar division, with the name the
// corporation gave it when there is one, e.g. "Meadow Works: Fuel
// (Division 3)".
func (n Names) DivisionLabel(ownerID int64, division int) string {
	name := ""
	if d := n.Owners[ownerID].Divisions; division >= 1 && division <= len(d) {
		name = d[division-1]
	}
	if name == "" {
		return fmt.Sprintf("%s: Division %d", n.ownerName(ownerID), division)
	}
	return fmt.Sprintf("%s: %s (Division %d)", n.ownerName(ownerID), name, division)
}

// canName is the name a player gave the can, or its type's name.
func (n Names) canName(itemID, typeID int64) string {
	if name := n.Assets[itemID]; name != "" {
		return name
	}
	if n.TypeName != nil {
		if name := n.TypeName(typeID); name != "" {
			return name
		}
	}
	return "Container"
}

// Choice is a container a stockpile at the place can be narrowed to.
type Choice struct {
	Value string `json:"value"` // Container.Value
	Label string `json:"label"`
	Group string `json:"group"` // Personal Hangars, Corporation Divisions or Containers
}

// Choice groups, in the order they're offered.
const (
	GroupHangars   = "Personal Hangars"
	GroupDivisions = "Corporation Divisions"
	GroupCans      = "Containers"
)

// at works out which containers of the owners' assets at one place can be
// picked, and where each of their items is.
type at struct {
	placeID int64
	byID    map[int64]Asset
	isCan   func(typeID int64) bool
	// where memoizes container: the container each item is directly in
	where map[int64]Container
}

func newAt(placeID int64, assets []Asset, isCan func(int64) bool) *at {
	a := &at{placeID: placeID, byID: make(map[int64]Asset, len(assets)), isCan: isCan, where: map[int64]Container{}}
	for _, asset := range assets {
		a.byID[asset.ItemID] = asset
	}
	return a
}

// container is the hangar, division or can an item sits directly in, or a
// zero Container when it's anywhere else, such as a ship's cargo, a
// delivery hangar, or a can inside one.
func (a *at) container(item Asset) Container {
	if c, ok := a.where[item.ItemID]; ok {
		return c
	}
	a.where[item.ItemID] = Container{} // stops a broken loop of containers
	var c Container
	if item.LocationID == a.placeID {
		switch {
		case item.Flag == "Hangar":
			c = Container{Kind: ContainerHangar, OwnerID: item.OwnerID}
		case divisionOf(item.Flag) != 0:
			// the corporation's own structure, which has no office
			c = Container{Kind: ContainerDivision, OwnerID: item.OwnerID, Division: divisionOf(item.Flag)}
		}
	} else if parent, ok := a.byID[item.LocationID]; ok && parent.OwnerID == item.OwnerID {
		switch {
		case parent.Flag == "OfficeFolder" && divisionOf(item.Flag) != 0:
			c = Container{Kind: ContainerDivision, OwnerID: item.OwnerID, Division: divisionOf(item.Flag)}
		case a.pickable(parent):
			c = Container{Kind: ContainerCan, OwnerID: item.OwnerID, ItemID: parent.ItemID}
		}
	}
	a.where[item.ItemID] = c
	return c
}

// pickable reports whether the item is a can that sits in a hangar, a
// division or another such can, so not in a ship.
func (a *at) pickable(item Asset) bool {
	return item.Singleton && a.isCan(item.TypeID) && a.container(item).Kind != ""
}

// hasDivisions reports whether the corporation has an office at the place, or
// keeps items in division hangars there.
func (a *at) hasDivisions(ownerID int64) bool {
	for _, item := range a.byID {
		if item.OwnerID != ownerID {
			continue
		}
		if item.Flag == "OfficeFolder" && item.LocationID == a.placeID {
			return true
		}
		if item.LocationID == a.placeID && divisionOf(item.Flag) != 0 {
			return true
		}
	}
	return false
}

// in reports whether the item is inside c, directly or in cans within it.
func (a *at) in(item Asset, c Container) bool {
	for range 20 {
		where := a.container(item)
		switch {
		case where.Kind == "":
			return false
		case where.Kind == c.Kind && where.OwnerID == c.OwnerID && where.ItemID == c.ItemID && where.Division == c.Division:
			return true
		case where.Kind != ContainerCan:
			return false
		}
		item = a.byID[where.ItemID]
	}
	return false
}

// Label names the container, e.g. "Fuel Can in Skye's hangar". found is
// false when it isn't at the place any more.
func (a *at) label(c Container, names Names) (label string, found bool) {
	switch c.Kind {
	case ContainerHangar:
		return names.HangarLabel(c.OwnerID), true
	case ContainerDivision:
		if !a.hasDivisions(c.OwnerID) {
			return "", false
		}
		return names.DivisionLabel(c.OwnerID, c.Division), true
	case ContainerCan:
		can, ok := a.byID[c.ItemID]
		if !ok || can.OwnerID != c.OwnerID || !a.pickable(can) {
			return "", false
		}
		parent, _ := a.label(a.container(can), names)
		return names.canName(can.ItemID, can.TypeID) + " in " + parent, true
	}
	return "", false
}

// Choices lists the containers at the place that a stockpile there can be
// narrowed to: the personal hangars of characters with something there, all
// seven divisions of corporations with an office there, then every can in
// those, labelled with where it is. assets are the owners' saved assets at
// the place; owners only those that are the user's. isCan tells cargo
// containers from other types.
func Choices(placeID int64, owners map[int64]Owner, assets []Asset, names Names, isCan func(int64) bool) []Choice {
	a := newAt(placeID, assets, isCan)
	var hangars, divisions, cans []Choice
	seenHangar := map[int64]bool{}
	seenDivisions := map[int64]bool{}
	for _, item := range assets {
		owner, ok := owners[item.OwnerID]
		if !ok {
			continue
		}
		if !owner.Corporation && !seenHangar[owner.ID] {
			seenHangar[owner.ID] = true
			c := Container{Kind: ContainerHangar, OwnerID: owner.ID}
			hangars = append(hangars, Choice{Value: c.Value(), Label: names.HangarLabel(owner.ID), Group: GroupHangars})
		}
		if owner.Corporation && !seenDivisions[owner.ID] && a.hasDivisions(owner.ID) {
			seenDivisions[owner.ID] = true
			for d := 1; d <= Divisions; d++ {
				c := Container{Kind: ContainerDivision, OwnerID: owner.ID, Division: d}
				divisions = append(divisions, Choice{Value: c.Value(), Label: names.DivisionLabel(owner.ID, d), Group: GroupDivisions})
			}
		}
		if a.pickable(item) {
			c := Container{Kind: ContainerCan, OwnerID: item.OwnerID, ItemID: item.ItemID}
			label, _ := a.label(c, names)
			cans = append(cans, Choice{Value: c.Value(), Label: label, Group: GroupCans})
		}
	}
	byLabel := func(x, y Choice) int { return Compare(x.Label, y.Label) }
	slices.SortFunc(hangars, byLabel)
	slices.SortStableFunc(divisions, func(x, y Choice) int {
		return strings.Compare(strings.SplitN(x.Label, ":", 2)[0], strings.SplitN(y.Label, ":", 2)[0])
	})
	slices.SortFunc(cans, byLabel)
	return slices.Concat(hangars, divisions, cans)
}

// ContainerStock is what's in one stockpile's container.
type ContainerStock struct {
	Found bool   // false when the container isn't at the stockpile's place any more
	Label string // its name now, when found
	Units map[int64]int64
	Runs  map[int64]BlueprintRuns
}

// InContainer counts what's in the container at the place, including in
// cans inside it. assets and blueprints are the container owner's saved
// ones at the place. Modules fitted to ships don't count, as at a place.
func InContainer(c Container, placeID int64, assets []Asset, blueprints []Blueprint, names Names, isCan func(int64) bool) ContainerStock {
	a := newAt(placeID, assets, isCan)
	stock := ContainerStock{Units: map[int64]int64{}, Runs: map[int64]BlueprintRuns{}}
	stock.Label, stock.Found = a.label(c, names)
	if !stock.Found {
		return stock
	}
	inside := map[int64]bool{}
	for _, item := range assets {
		if item.OwnerID == c.OwnerID && a.in(item, c) {
			inside[item.ItemID] = true
			if !strings.Contains(item.Flag, "Slot") {
				stock.Units[item.TypeID] += item.Quantity
			}
		}
	}
	if c.Kind == ContainerCan {
		inside[c.ItemID] = true // only as a location below
	}
	for _, bp := range blueprints {
		// a blueprint is normally one of the assets too, but go by where
		// it is in case the two were saved at different times
		in := inside[bp.ItemID] && bp.ItemID != c.ItemID
		if !in {
			if parent, ok := a.byID[bp.LocationID]; ok && inside[parent.ItemID] && a.isCan(parent.TypeID) {
				in = true
			}
		}
		if bp.OwnerID != c.OwnerID || !in {
			continue
		}
		runs := stock.Runs[bp.TypeID]
		if bp.Quantity == -2 {
			runs.Runs += bp.Runs
		} else {
			runs.BPO = true
		}
		stock.Runs[bp.TypeID] = runs
	}
	return stock
}

// Where names the container each item at one place sits in, for listing
// things by where they are.
type Where struct {
	a     *at
	names Names
}

// NewWhere works out the containers among the owners' saved assets at the
// place. isCan tells cargo containers from other types.
func NewWhere(placeID int64, assets []Asset, names Names, isCan func(int64) bool) Where {
	return Where{a: newAt(placeID, assets, isCan), names: names}
}

// Label names the hangar, division or can the item sits in, e.g. "Fuel Can
// in Skye's hangar", or "" when it's anywhere else, such as a ship's cargo
// or a delivery hangar. The item needn't be one of the assets, so a
// blueprint can be placed by its own location.
func (w Where) Label(item Asset) string {
	label, _ := w.a.label(w.a.container(item), w.names)
	return label
}
