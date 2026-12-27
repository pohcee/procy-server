package chserver

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"

	"github.com/gorilla/mux"

	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/monitoring"
	"github.com/pohcee/procy-server/server/routes"
	"github.com/pohcee/procy-server/share/devicesettings"
	"github.com/pohcee/procy-server/share/models"
	"github.com/pohcee/procy-server/share/query"
)

// handleRefreshUpdatesStatus handles GET /clients/{client_id}/updates-status
func (al *APIListener) handleRefreshUpdatesStatus(w http.ResponseWriter, req *http.Request) {
	vars := mux.Vars(req)
	clientID := vars[routes.ParamClientID]
	if clientID == "" {
		al.jsonErrorResponseWithTitle(w, http.StatusBadRequest, "client id is missing")
		return
	}

	client, err := al.activeClient(req.Context(), clientID)
	if err != nil {
		al.jsonErrorResponse(w, http.StatusInternalServerError, err)
		return
	}
	if client == nil {
		al.jsonErrorResponseWithTitle(w, http.StatusNotFound, fmt.Sprintf("client with id %s not found", clientID))
		return
	}

	err = al.dispatcher.RefreshUpdatesStatus(req.Context(), client.GetID())
	if err != nil {
		al.jsonErrorResponse(w, http.StatusInternalServerError, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// handleGetClientMetrics handles GET /clients/{client_id}/metrics
func (al *APIListener) handleGetClientMetrics(w http.ResponseWriter, req *http.Request) {
	vars := mux.Vars(req)
	clientID := vars[routes.ParamClientID]

	queryOptions := query.NewOptions(req, monitoring.ClientMetricsSortDefault, monitoring.ClientMetricsFilterDefault, monitoring.ClientMetricsFieldsDefault)

	payload, err := al.monitoringService.ListClientMetrics(req.Context(), clientID, queryOptions)
	if err != nil {
		if err == sql.ErrNoRows {
			al.jsonErrorResponseWithTitle(w, http.StatusNotFound, fmt.Sprintf("metrics for client with id %q not found", clientID))
			return
		}
		al.jsonError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusOK, payload)
}

// measuredCards returns the network cards the client measures (nil: none as that kind): what it answered that it runs
// with the settings from the server, else what its configuration file sets.
func (al *APIListener) measuredCards(ctx context.Context, client *clientdata.Client) (lan, wan *models.NetworkCard) {
	if al.deviceProfiles != nil {
		l, w, ok, err := al.deviceProfiles.RunningCards(ctx, client.GetID())
		if err != nil {
			al.Errorf("client %s: its settings: %v", client.GetID(), err)
		}
		if ok {
			return networkCard(l), networkCard(w)
		}
	}
	if c := client.GetMonitoringConfig(); c != nil {
		return c.LanCard, c.WanCard
	}
	return nil, nil
}

func networkCard(c *devicesettings.Card) *models.NetworkCard {
	if c == nil {
		return nil
	}
	return &models.NetworkCard{Name: c.Name, MaxSpeed: c.MaxMbps}
}

// handleGetClientGraphMetrics handles GET /clients/{client_id}/graph-metrics
func (al *APIListener) handleGetClientGraphMetrics(w http.ResponseWriter, req *http.Request) {
	vars := mux.Vars(req)
	clientID := vars[routes.ParamClientID]

	client, err := al.clientService.GetActiveByID(req.Context(), clientID)
	if err != nil {
		al.jsonErrorResponse(w, http.StatusInternalServerError, err)
		return
	}
	if client == nil {
		al.jsonErrorResponseWithTitle(w, http.StatusNotFound, fmt.Sprintf("client with id %s not found", clientID))
		return
	}

	queryOptions := query.NewOptions(req, monitoring.ClientGraphMetricsSortDefault, monitoring.ClientGraphMetricsFilterDefault, monitoring.ClientGraphMetricsFieldsDefault)
	requestInfo := query.ParseRequestInfo(req)

	lan, wan := al.measuredCards(req.Context(), client)

	payload, err := al.monitoringService.ListClientGraphMetrics(req.Context(), clientID, queryOptions, requestInfo, lan != nil, wan != nil)
	if err != nil {
		if err == sql.ErrNoRows {
			al.jsonErrorResponseWithTitle(w, http.StatusNotFound, fmt.Sprintf("graph-metrics for client with id %q not found", clientID))
			return
		}
		al.jsonError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusOK, payload)
}

// handleGetClientGraphMetricsGraph handles /clients/{client_id}/graph-metrics/{"+routeParamGraphName+"}
func (al *APIListener) handleGetClientGraphMetricsGraph(w http.ResponseWriter, req *http.Request) {
	vars := mux.Vars(req)
	clientID := vars[routes.ParamClientID]
	graph := vars[routes.ParamGraphName]

	queryOptions := query.NewOptions(req, monitoring.ClientGraphMetricsSortDefault, monitoring.ClientGraphMetricsFilterDefault, monitoring.ClientGraphMetricsFieldsDefault)

	client, err := al.clientService.GetActiveByID(req.Context(), clientID)
	if err != nil {
		al.jsonErrorResponse(w, http.StatusInternalServerError, err)
		return
	}
	if client == nil {
		al.jsonErrorResponseWithTitle(w, http.StatusNotFound, fmt.Sprintf("client with id %s not found", clientID))
		return
	}

	lan, wan := al.measuredCards(req.Context(), client)

	payload, err := al.monitoringService.ListClientGraph(req.Context(), clientID, queryOptions, graph, lan, wan)
	if err != nil {
		if err == sql.ErrNoRows {
			al.jsonErrorResponseWithTitle(w, http.StatusNotFound, fmt.Sprintf("graph-metrics for client with id %q not found", clientID))
			return
		}
		al.jsonError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusOK, payload)
}

// handleGetClientMountpoints handles GET /clients/{client_id}/mountpoints
func (al *APIListener) handleGetClientMountpoints(w http.ResponseWriter, req *http.Request) {
	vars := mux.Vars(req)
	clientID := vars[routes.ParamClientID]

	queryOptions := query.NewOptions(req, monitoring.ClientMountpointsSortDefault, monitoring.ClientMountpointsFilterDefault, monitoring.ClientMountpointsFieldsDefault)

	payload, err := al.monitoringService.ListClientMountpoints(req.Context(), clientID, queryOptions)
	if err != nil {
		if err == sql.ErrNoRows {
			al.jsonErrorResponseWithTitle(w, http.StatusNotFound, fmt.Sprintf("mountpoints for client with id %q not found", clientID))
			return
		}
		al.jsonError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusOK, payload)
}

// handleMonitoringDisabled returns Not Found (404) when monitoring is disabled
func (al *APIListener) handleMonitoringDisabled(w http.ResponseWriter, _ *http.Request) {
	al.jsonErrorResponseWithTitle(w, http.StatusNotFound, "monitoring disabled. re-enable to view monitoring statistics.")
}
