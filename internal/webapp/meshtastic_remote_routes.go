package webapp

import (
	"net/http"

	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
	"github.com/rbenzing/meshbridge/internal/radios"
	"github.com/rbenzing/meshbridge/internal/session"
)

// registerMeshtasticMaintenance adds the Meshtastic maintenance and remote
// node administration API (docs/ADMIN-AUDIT.md, docs/MESHTASTIC-ADMIN.md).
// Disruptive and destructive operations (meshtastic.reboot, .shutdown,
// .factory-reset-config, .factory-reset-device, .nodedb-reset,
// .remote-reboot) go through admin/plan and admin/execute. Remote calls
// wait on the mesh and are long routes; their requests are POSTs because
// they carry the target's public key.
func registerMeshtasticMaintenance(api *http.ServeMux, h *radios.Hub, radio func(*http.Request) *radios.Entry) {
	getRoute(api, "meshtastic/device-state", func(r *http.Request) (session.MeshtasticDeviceState, error) {
		if _, err := query(r); err != nil {
			return session.MeshtasticDeviceState{}, err
		}
		return h.MeshtasticDeviceState(radio(r))
	})
	type operationRequest struct {
		Operation string `json:"operation"`
		session.MeshtasticCommand
	}
	postRoute(api, "meshtastic/operation", func(r *http.Request, v operationRequest) (session.MeshtasticOperationResult, error) {
		return h.MeshtasticNodeOperation(radio(r), v.Operation, v.MeshtasticCommand)
	})
	type targetRequest struct {
		Target mt.RemoteTarget `json:"target"`
	}
	postRoute(api, "meshtastic/remote/state", func(r *http.Request, v targetRequest) (session.MeshtasticRemoteState, error) {
		return h.MeshtasticRemoteState(radio(r), v.Target)
	})
	type sectionRequest struct {
		Target  mt.RemoteTarget `json:"target"`
		Section string          `json:"section"`
	}
	postRoute(api, "meshtastic/remote/section", func(r *http.Request, v sectionRequest) (session.MeshtasticSection, error) {
		return h.MeshtasticRemoteSection(radio(r), v.Target, v.Section)
	})
	postRoute(api, "meshtastic/remote/plan", func(r *http.Request, v session.MeshtasticRemoteEdit) (session.MeshtasticRemotePlan, error) {
		return h.PlanMeshtasticRemote(radio(r), v)
	})
	postRoute(api, "meshtastic/remote/set", func(r *http.Request, v session.MeshtasticRemoteEdit) (session.MeshtasticRemoteResult, error) {
		return h.WriteMeshtasticRemote(radio(r), v)
	})
}
