package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/auth"
	"github.com/kanggu12/dcimsum/internal/store"
)

// Somebody who is given some sites, rooms or teams and not everything (store/scope.go) may call the operations below
// and no others: what they read is held to what they see by the store, and what they change is looked at there. An
// operation that is not here needs its role everywhere, so that one that is added is closed to them until somebody has
// thought about it; narrow_test.go then asks each of them for the names of other places.

// placed are those operations, each with the table that the {id} in its path is of. A thing that the person does not
// see is not there, whatever the operation does with it.
var placed = map[string]string{
	// What is their own.
	"logout": "", "getMe": "", "changePassword": "", "updatePrefs": "",
	"beginSecondStep": "", "confirmSecondStep": "", "endSecondStep": "", "renewRecoveryCodes": "",
	"getCalendar": "", "createCalendar": "", "deleteCalendar": "",
	"listTokens": "", "createToken": "", "revokeToken": "tokens",
	"listViews": "", "createView": "", "getView": "saved_views", "updateView": "saved_views", "deleteView": "saved_views",
	"events": "", "listPresence": "", "putPresence": "rooms", "deletePresence": "rooms",
	// What is the same for every place.
	"getSettings": "", "listFactCatalog": "", "listMetrics": "", "listRoles": "", "getRole": "", "listCustomFields": "",
	"listGateways": "", "getGateway": "gateways",
	"listDeviceModels": "", "getDeviceModel": "", "getModelDraw": "", "getModelFacts": "", "searchModelLibrary": "", "listModelMakers": "", "exportDeviceModels": "",
	// A wanted version is of a model, wherever its devices are; to say one takes the role everywhere.
	"listFirmware": "", "listFirmwareDevices": "", "exportFirmware": "", "getFirmwareWant": "",

	"getOverview": "", "getWall": "", "search": "", "getPlaceGraph": "", "getRackGraph": "", "listLimits": "", "setLimits": "",
	"getEnergy": "", "exportEnergy": "", "listEnergyMeters": "", "listMeterDevices": "", "setEnergyMeters": "", "listEnergyBills": "", "setEnergyBills": "",
	"getReliability": "", "exportReliability": "", "listReliabilityTargets": "", "setReliabilityTarget": "",
	"listTeams": "", "getTeam": "teams", "assignTeam": "", "listTeamUsage": "", "exportTeamUsage": "",
	"listSites": "", "getSite": "sites", "updateSite": "sites",
	"listRooms": "", "getRoom": "rooms", "createRoom": "", "updateRoom": "rooms", "saveLayout": "rooms", "addRacks": "rooms",
	"getRoomPicture": "rooms", "putRoomPicture": "rooms", "deleteRoomPicture": "rooms", "drawRoomPlan": "rooms",
	"listRoomObjects": "", "getRoomObject": "room_objects", "createRoomObject": "", "updateRoomObject": "room_objects", "deleteRoomObject": "room_objects",
	"listRacks": "", "getRack": "racks", "createRack": "", "updateRack": "racks", "deleteRack": "racks", "copyRack": "racks",
	"getRackDevicesGraph": "racks", "getRackImage": "racks", "listRackUplinks": "racks",
	"listRackReservations": "", "getRackReservation": "rack_reservations", "createRackReservation": "", "createRackReservations": "",
	"updateRackReservation": "rack_reservations", "deleteRackReservation": "rack_reservations", "deleteRackReservations": "", "extendRackReservations": "", "exportRackReservations": "",
	"findSpace": "",
	// Labels are of the things they see. What a label looks like and where it is printed are of no place: whoever has a
	// role somewhere uses them, and changing them takes the role everywhere.
	"listLabels": "", "exportLabels": "", "tryLabel": "", "listLabelTemplates": "", "getLabelTemplate": "", "listLabelFields": "",
	"listLabelPrinters": "", "getLabelPrinter": "", "printLabels": "",
	// Nobody finds a picture of a text without the text, which is where its name is.
	"addTextPicture": "", "getTextPicture": "",

	"listDevices": "", "getDevice": "devices", "createDevice": "", "createDevices": "", "updateDevice": "devices", "deleteDevice": "devices", "deleteDevices": "",
	"bulkUpdateDevices": "", "moveDevices": "", "compareDevices": "", "exportDevices": "",
	"listDeviceChanges": "devices", "getDeviceFacts": "devices", "getDeviceFeeds": "devices", "getDeviceForecast": "devices", "getDeviceGraph": "devices",
	"listDeviceMACs": "devices", "getPDULoad": "devices", "listDevicePorts": "devices", "listDeviceRuns": "devices", "getDeviceTimeline": "devices", "tracePort": "devices",
	"getDeviceCredentials": "devices", "getDevicePower": "devices", "getSerialLog": "devices", "downloadSerialLog": "devices", "setPDUCircuit": "devices",
	"checkDeviceConnection": "devices", "collect": "", "warranties": "",
	"openConsole": "devices", "listConsoles": "", "closeConsole": "", "streamConsole": "", "openKVM": "devices", "listKVM": "", "closeKVM": "", "streamKVM": "",

	"listIssues": "", "getIssuesGraph": "", "ackIssue": "issues", "ackIssues": "", "listEvents": "", "getEventsGraph": "",
	"listSystems": "", "listBMCs": "", "getReads": "", "listActivity": "", "listDrift": "", "listDuplicates": "", "listOutliers": "", "acceptDrift": "",
	"listJobs": "", "getJob": "jobs", "listJobRuns": "jobs", "cancelJob": "jobs",
	"listAudit": "", "listAuditActors": "", "getAudit": "",

	"listCables": "", "getCable": "cables", "traceCable": "cables", "createCable": "", "updateCable": "cables", "deleteCable": "cables", "connectPorts": "",
	"listCableLinks": "", "getCableMap": "",
	"listPrefixes": "", "getPrefix": "prefixes", "listPrefixAddresses": "prefixes", "createPrefix": "", "updatePrefix": "prefixes", "deletePrefix": "prefixes",
	"listReservations": "", "getReservation": "ip_reservations", "createReservation": "", "updateReservation": "ip_reservations", "deleteReservation": "ip_reservations",
	"listClusters": "", "getCluster": "clusters", "listClusterNodes": "",

	"getPowerChain": "", "getPowerFailure": "", "listPlant": "", "listPowerActions": "", "listPowerSteps": "", "listPowerNodes": "", "listPowerOutlets": "",
	"listPowerSources": "", "getPowerSource": "power_sources",
	"listPowerPanels": "", "getPowerPanel": "power_panels", "createPowerPanel": "", "updatePowerPanel": "power_panels", "deletePowerPanel": "power_panels", "addPowerCircuits": "power_panels", "buildPower": "",
	"listPowerCircuits": "", "getPowerCircuit": "power_circuits", "createPowerCircuit": "", "updatePowerCircuit": "power_circuits", "deletePowerCircuit": "power_circuits",
	"orderPower": "", "putBackNodes": "", "listSignedIn": "",

	"listPhotos": "", "getPhoto": "photos", "getPhotoFile": "photos", "getPhotoThumbnail": "photos", "createPhoto": "", "updatePhoto": "photos", "deletePhoto": "photos",
	"getDeviceParts": "devices",
	"listDisposals":  "", "getDisposal": "disposals", "createDisposal": "", "createDisposals": "", "updateDisposal": "disposals", "deleteDisposal": "disposals", "finishDisposals": "", "exportDisposals": "",
	"listRmas": "", "getRma": "rmas", "createRma": "", "updateRma": "rmas", "deleteRma": "rmas", "stepRma": "rmas", "addRmaNote": "rmas", "deleteRmaNote": "rmas", "exportRmas": "",
	"listRcas": "", "getRca": "rcas", "createRca": "", "updateRca": "rcas", "deleteRca": "rcas", "exportRcas": "", "suggestRca": "", "listRcaActions": "", "analyzeRcas": "", "gatherRca": "rcas", "stepRcaAction": "rcas",
	"addRcaEntry": "rcas", "updateRcaEntry": "rcas", "deleteRcaEntry": "rcas",
	"listSpares": "", "getSpare": "spares", "listSpareMoves": "", "createSpare": "", "updateSpare": "spares", "deleteSpare": "spares", "takeSpare": "spares", "putSpare": "spares",
	"listQuietTimes": "", "getQuietTime": "quiet_times", "createQuietTime": "", "updateQuietTime": "quiet_times", "deleteQuietTime": "quiet_times", "endQuietTime": "quiet_times",
	"listWorkOrders": "", "listWorkPeople": "", "getWorkOrder": "work_orders", "createWorkOrder": "", "updateWorkOrder": "work_orders", "deleteWorkOrder": "work_orders",
	"addWorkStep": "work_orders", "addWorkSteps": "work_orders", "orderWorkSteps": "work_orders", "updateWorkStep": "work_orders", "writeWorkStep": "work_orders", "deleteWorkStep": "work_orders",
	"planMoveCables": "work_orders", "doWorkStep": "work_orders", "undoWorkStep": "work_orders",
	"listRackChecks": "", "listRacksChecked": "", "getRackCheck": "rack_checks", "startRackCheck": "", "markRackCheck": "rack_checks", "addRackCheckFound": "rack_checks",
	"deleteRackCheckItem": "rack_checks", "endRackCheck": "rack_checks", "deleteRackCheck": "rack_checks", "settleRackCheckItem": "rack_checks",
}

// mayUse is whether the person may do something with devices that changes nothing on record, as collecting from them
// or turning them on: it takes the role of an operator where each of them is.
func (s *Server) mayUse(ctx context.Context, devices ...int64) error {
	if err := s.store.MayChange(ctx, s.store.Read(), "devices", devices...); err != nil {
		return s.fail(ctx, err)
	}
	return nil
}

// reaches is whether somebody may use a device now, and is asked while a console on it is open.
func (s *Server) reaches(ctx context.Context, a *store.Access, device int64) bool {
	if a == nil {
		return false
	}
	return s.store.MayChange(store.WithAccess(ctx, a), s.store.Read(), "devices", device) == nil
}

// atPlaces refuses an operation that somebody may not call with the places they are given, and one on a thing that they
// do not see or may not change.
func (s *Server) atPlaces(ctx context.Context, p *auth.Principal, op *huma.Operation, need string, param func(string) string) *Problem {
	if p.Everywhere(need) && !p.Access.Narrow() {
		return nil
	}
	table, ok := placed[op.OperationID]
	if !ok {
		if p.Everywhere(need) {
			return nil
		}
		return problem(http.StatusForbidden, "all_places", "This needs the "+need+" role everywhere; you have a role for some places.")
	}
	if table == "" {
		return nil
	}
	id, err := strconv.ParseInt(param("id"), 10, 64)
	if err != nil || id < 1 {
		// The operation itself says what is wrong with it.
		return nil
	}
	if need == viewer {
		var there map[int64]bool
		if there, err = s.store.VisibleIDs(ctx, s.store.Read(), table, []int64{id}); err == nil && !there[id] {
			err = store.ErrNotFound
		}
	} else {
		err = s.store.MayChange(ctx, s.store.Read(), table, id)
	}
	if err == nil {
		return nil
	}
	var out *Problem
	if errors.As(s.fail(ctx, err), &out) {
		return out
	}
	return problem(http.StatusInternalServerError, "", "The places could not be looked up.")
}
