package jobsapi

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/geo"
	"github.com/coderboy-yash/Real-Time-Delivery-Dispatch-Engine/internal/sites"
)

// SiteView is a site in API JSON.
type SiteView struct {
	sites.Site
	Location Point        `json:"location"`
	Stats    *sites.Stats `json:"stats,omitempty"`
}

func siteView(s sites.Site, st *sites.Stats) SiteView {
	return SiteView{Site: s, Location: Point{Lat: s.Location.Lat, Lng: s.Location.Lng}, Stats: st}
}

func (a *API) siteRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/sites", a.secret(a.createSite))
	mux.HandleFunc("GET /v1/sites", a.secret(a.listSites))
	mux.HandleFunc("GET /v1/sites/{id}", a.secret(a.getSite))
	mux.HandleFunc("PATCH /v1/sites/{id}", a.secret(a.updateSite))
}

func (a *API) createSite(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ExternalID string `json:"externalId"`
		Name       string `json:"name"`
		Address    string `json:"address"`
		Location   *Point `json:"location"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if req.Location == nil {
		writeError(w, http.StatusUnprocessableEntity, "location is required")
		return
	}
	s, err := a.sites.Create(r.Context(), callerOf(r).App.ID, sites.New{
		ExternalID: req.ExternalID, Name: req.Name, Address: req.Address,
		Location: geo.LatLng{Lat: req.Location.Lat, Lng: req.Location.Lng},
	})
	if a.siteError(w, err) {
		return
	}
	writeJSON(w, http.StatusCreated, siteView(s, nil))
}

func (a *API) listSites(w http.ResponseWriter, r *http.Request) {
	list, stats, err := a.sites.List(r.Context(), callerOf(r).App.ID, r.URL.Query().Get("includeArchived") == "true")
	if a.siteError(w, err) {
		return
	}
	views := make([]SiteView, len(list))
	for i, s := range list {
		st := stats[s.ID]
		views[i] = siteView(s, &st)
	}
	writeJSON(w, http.StatusOK, map[string]any{"sites": views})
}

func (a *API) getSite(w http.ResponseWriter, r *http.Request) {
	s, err := a.sites.Get(r.Context(), callerOf(r).App.ID, r.PathValue("id"))
	if a.siteError(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, siteView(s, nil))
}

func (a *API) updateSite(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name     *string `json:"name"`
		Address  *string `json:"address"`
		Location *Point  `json:"location"`
		Active   *bool   `json:"active"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	p := sites.Patch{Name: req.Name, Address: req.Address, Active: req.Active}
	if req.Location != nil {
		p.Location = &geo.LatLng{Lat: req.Location.Lat, Lng: req.Location.Lng}
	}
	s, err := a.sites.Update(r.Context(), callerOf(r).App.ID, r.PathValue("id"), p)
	if a.siteError(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, siteView(s, nil))
}

func (a *API) siteError(w http.ResponseWriter, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, sites.ErrNotFound):
		writeError(w, http.StatusNotFound, "site not found")
	case errors.Is(err, sites.ErrDuplicate):
		writeError(w, http.StatusConflict, "a site with this externalId already exists")
	case errors.Is(err, sites.ErrInvalid):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
	default:
		a.log.Error("sites call failed", "error", err)
		writeError(w, http.StatusInternalServerError, "could not complete the request")
	}
	return true
}
