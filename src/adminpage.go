package main

import (
	"MeadowWorksTools/src/auth"
	"MeadowWorksTools/src/db"
	"MeadowWorksTools/src/fixedprices"
	"MeadowWorksTools/src/sde"
	"context"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The Admin pages are only for the users of the characters named in
// ADMIN_CHARACTERS in config/.env. Everyone else gets a plain 404, so they
// can't tell the pages are there. The Fixed Prices page sets prices that win
// over the daily Jita sell price everywhere things are valued, for items
// such as Titans that rarely have a Jita price worth using.

// noteMaxLength caps a fixed price's note.
const noteMaxLength = 200

// isAdmin reports whether the signed-in user has a character named in
// ADMIN_CHARACTERS.
func isAdmin(ctx context.Context, sess *auth.Session) bool {
	list := auth.AdminCharacters()
	if sess == nil || strings.TrimSpace(list) == "" {
		return false
	}
	if auth.IsAdminCharacter(list, sess.CharacterID, sess.CharacterName) {
		return true
	}
	characters, err := db.ListUserCharacters(ctx, sess.UserID)
	if err != nil {
		log.Printf("isAdmin: %v", err)
		return false
	}
	for _, character := range characters {
		if auth.IsAdminCharacter(list, character.CharacterID, character.CharacterName) {
			return true
		}
	}
	return false
}

// requireAdmin lets only admins through, answering everyone else, signed in
// or not, with a 404.
func requireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sess, ok := auth.CurrentSession(r)
		if !ok || !isAdmin(r.Context(), sess) {
			http.NotFound(w, r)
			return
		}
		next(w, r)
	}
}

// fixedPriceRow is an item's fixed price in force now.
type fixedPriceRow struct {
	TypeID int64
	Name   string
	Price  float64
	Jita   *float64 // the latest Jita sell price, nil when there's none
	Since  time.Time
	Note   string
	SetBy  string
}

// fixedPriceChangeRow is one change in the history.
type fixedPriceChangeRow struct {
	TypeID int64
	Name   string
	From   time.Time
	Price  *float64 // nil when the fixed price was removed
	Note   string
	SetBy  string
	SetAt  time.Time
}

// fixedPriceForm is what the Set Fixed Price form shows.
type fixedPriceForm struct {
	TypeID int64
	Name   string
	Price  string
	Note   string
}

func renderAdminPrices(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	form := fixedPriceForm{}
	message := ""
	if id, err := strconv.ParseInt(q.Get("saved"), 10, 64); err == nil {
		message = "Saved the fixed price of " + sde.TypeName(id) + "."
	}
	if id, err := strconv.ParseInt(q.Get("removed"), 10, 64); err == nil {
		message = "Removed the fixed price of " + sde.TypeName(id) + ". It's valued at its Jita price again from today."
	}
	editID, _ := strconv.ParseInt(q.Get("edit"), 10, 64)
	showAdminPrices(w, r, form, editID, message, "")
}

// showAdminPrices renders the Fixed Prices page. editID fills the form with
// that item's fixed price.
func showAdminPrices(w http.ResponseWriter, r *http.Request, form fixedPriceForm, editID int64, message, formError string) {
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	data := struct {
		Form    fixedPriceForm
		Rows    []fixedPriceRow
		History []fixedPriceChangeRow
		Message string
		Error   string
	}{Form: form, Message: message, Error: formError}

	changes, err := db.LoadFixedPriceChanges(ctx, nil)
	if err != nil {
		log.Printf("renderAdminPrices: %v", err)
		http.Error(w, "could not load the fixed prices: "+err.Error(), http.StatusInternalServerError)
		return
	}
	current := fixedprices.Current(changes)
	ids := make([]int64, len(current))
	for i, change := range current {
		ids[i] = change.TypeID
	}
	jita, err := db.LoadLatestJitaPricesOnly(ctx, ids)
	if err != nil {
		log.Printf("renderAdminPrices: Jita prices: %v", err)
		http.Error(w, "could not load saved prices: "+err.Error(), http.StatusInternalServerError)
		return
	}
	for _, change := range current {
		row := fixedPriceRow{TypeID: change.TypeID, Name: sde.TypeName(change.TypeID), Price: *change.Price,
			Since: change.From, Note: change.Note, SetBy: change.SetBy}
		if price, ok := jita[change.TypeID]; ok {
			row.Jita = &price
		}
		data.Rows = append(data.Rows, row)
		if change.TypeID == editID {
			data.Form = fixedPriceForm{TypeID: row.TypeID, Name: row.Name, Price: isk(row.Price), Note: row.Note}
		}
	}
	slices.SortFunc(data.Rows, func(a, b fixedPriceRow) int { return strings.Compare(a.Name, b.Name) })
	for i := len(changes) - 1; i >= 0; i-- {
		change := changes[i]
		data.History = append(data.History, fixedPriceChangeRow{TypeID: change.TypeID, Name: sde.TypeName(change.TypeID), From: change.From,
			Price: change.Price, Note: change.Note, SetBy: change.SetBy, SetAt: change.SetAt})
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if formError != "" {
		w.WriteHeader(http.StatusBadRequest)
	}
	if err := tmpl.ExecuteTemplate(w, "admin_prices.html", data); err != nil {
		log.Printf("renderAdminPrices: %v", err)
	}
}

// today is the UTC day a fixed price set now applies from.
func today() time.Time {
	now := time.Now().UTC()
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
}

func handleSetFixedPrice(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	sess, _ := auth.CurrentSession(r)
	form := fixedPriceForm{
		Name:  strings.TrimSpace(r.FormValue("name")),
		Price: strings.TrimSpace(r.FormValue("price")),
		Note:  strings.TrimSpace(r.FormValue("note")),
	}
	var item sde.Item
	var found bool
	if id, err := strconv.ParseInt(r.FormValue("type_id"), 10, 64); err == nil {
		item, found = sde.Get(id)
	} else if form.Name != "" {
		item, found = sde.Find(form.Name)
	}
	if !found {
		showAdminPrices(w, r, form, 0, "", "Pick an item from the list as you type its name.")
		return
	}
	form.TypeID, form.Name = item.ID, item.Name
	price, err := fixedprices.ParsePrice(form.Price)
	if err != nil {
		showAdminPrices(w, r, form, 0, "", "Price: "+err.Error()+".")
		return
	}
	if len([]rune(form.Note)) > noteMaxLength {
		showAdminPrices(w, r, form, 0, "", fmt.Sprintf("Keep the note to %d characters.", noteMaxLength))
		return
	}
	if err := db.SaveFixedPrice(r.Context(), item.ID, today(), &price, form.Note, sess.CharacterName); err != nil {
		log.Printf("handleSetFixedPrice: %v", err)
		showAdminPrices(w, r, form, 0, "", "Couldn't save the fixed price: "+err.Error())
		return
	}
	http.Redirect(w, r, "/admin/prices?saved="+url.QueryEscape(strconv.FormatInt(item.ID, 10)), http.StatusSeeOther)
}

func handleRemoveFixedPrice(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	sess, _ := auth.CurrentSession(r)
	typeID, err := strconv.ParseInt(r.FormValue("type_id"), 10, 64)
	if err != nil {
		http.Error(w, "invalid type_id", http.StatusBadRequest)
		return
	}
	changes, err := db.LoadFixedPriceChanges(r.Context(), []int64{typeID})
	if err != nil {
		log.Printf("handleRemoveFixedPrice: %v", err)
		http.Error(w, "could not load the fixed price: "+err.Error(), http.StatusInternalServerError)
		return
	}
	if len(fixedprices.Current(changes)) == 0 {
		http.Redirect(w, r, "/admin/prices", http.StatusSeeOther) // already removed
		return
	}
	if err := db.SaveFixedPrice(r.Context(), typeID, today(), nil, "", sess.CharacterName); err != nil {
		log.Printf("handleRemoveFixedPrice: %v", err)
		http.Error(w, "could not remove the fixed price: "+err.Error(), http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/admin/prices?removed="+strconv.FormatInt(typeID, 10), http.StatusSeeOther)
}
