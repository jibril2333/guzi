package api

import (
	"cmp"
	"database/sql"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/rei/guzi/internal/price"
	"github.com/rei/guzi/internal/store"
)

// pricedItem is an item with the amount its price names, which a purchase
// starts out with.
type pricedItem struct {
	store.Item
	Yen int `json:"yen,omitempty"`
}

func priced(items []store.Item) []pricedItem {
	out := make([]pricedItem, 0, len(items))
	for _, it := range items {
		out = append(out, pricedItem{it, price.Yen(it.Price)})
	}
	return out
}

type purchasesView struct {
	Items []store.Purchase `json:"items"`
	// Months sums up what was ordered, the latest month first.
	Months []month `json:"months"`
}

type month struct {
	Month string `json:"month"` // YYYY-MM
	Count int    `json:"count"`
	Yen   int    `json:"yen"`
}

func (s *Server) purchases(w http.ResponseWriter, r *http.Request) {
	ps, err := s.Store.Purchases(r.Context())
	if err != nil {
		httpError(w, err)
		return
	}
	writeJSON(w, purchasesView{Items: ps, Months: months(ps)})
}

func months(ps []store.Purchase) []month {
	out := []month{}
	for _, p := range ps {
		if len(p.Day) < 7 {
			continue
		}
		name := p.Day[:7]
		i := slices.IndexFunc(out, func(m month) bool { return m.Month == name })
		if i < 0 {
			i = len(out)
			out = append(out, month{Month: name})
		}
		out[i].Count += p.Count
		if p.Yen != nil {
			out[i].Yen += *p.Yen * p.Count
		}
	}
	slices.SortFunc(out, func(a, b month) int { return cmp.Compare(b.Month, a.Month) })
	return out
}

func (s *Server) setPurchase(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ThemeID int64  `json:"themeId"`
		Item    string `json:"item"`
		State   string `json:"state"` // "" to forget it
		Yen     *int   `json:"yen"`
		Count   int    `json:"count"`
		Day     string `json:"day"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	var err error
	if in.State == "" {
		err = s.Store.DropPurchase(r.Context(), in.ThemeID, in.Item)
	} else {
		if in.State == "want" {
			in.Day = "" // it has not been ordered
		}
		_, badDay := time.Parse(time.DateOnly, in.Day)
		switch {
		case !slices.Contains(store.PurchaseStates, in.State):
			badRequest(w, "invalid state")
			return
		case in.Yen != nil && (*in.Yen < 0 || *in.Yen > 10_000_000):
			badRequest(w, "单价应为 0–10000000 円")
			return
		case in.Count < 1 || in.Count > 999:
			badRequest(w, "数量应为 1–999")
			return
		case in.State != "want" && badDay != nil:
			badRequest(w, "下单日期无效")
			return
		}
		p := store.Purchase{State: in.State, Yen: in.Yen, Count: in.Count, Day: in.Day}
		p.ThemeID, p.Name = in.ThemeID, in.Item
		err = s.Store.SetPurchase(r.Context(), p)
	}
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if err != nil {
		httpError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
