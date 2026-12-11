package webapp

import (
	"net/http"

	mc "github.com/rbenzing/meshbridge/internal/protocol/meshcore"
	"github.com/rbenzing/meshbridge/internal/radios"
)

// registerMeshCoreMaintenance adds the MeshCore maintenance routes that are
// not privileged operations (docs/MESHCORE-ADMIN.md): the BLE pairing PIN,
// a remote node's statistics reset, the sealed identity key export and the
// reconnect check status. Reboot, factory reset, identity import and remote
// reboot go through admin/plan and admin/execute.
func registerMeshCoreMaintenance(api *http.ServeMux, h *radios.Hub, radio func(*http.Request) *radios.Entry) {
	postRoute(api, "meshcore/device-pin", func(r *http.Request, v mc.DevicePINRequest) (mc.DevicePINResult, error) {
		return h.CoreSetDevicePIN(radio(r), v)
	})
	postRoute(api, "meshcore/remote/clear-stats", func(r *http.Request, v mc.RemoteClearStatsRequest) (mc.RemoteClearStatsResult, error) {
		return h.CoreRemoteClearStats(radio(r), v)
	})
	postRoute(api, "meshcore/identity/export", func(r *http.Request, v radios.IdentityExportRequest) (radios.SealedIdentity, error) {
		return h.CoreExportIdentityKey(radio(r), v)
	})
	getRoute(api, "meshcore/reconnect-check", func(r *http.Request) (radios.CoreReconnectStatus, error) {
		if _, err := query(r); err != nil {
			return radios.CoreReconnectStatus{}, err
		}
		return h.CoreReconnectStatus(radio(r)), nil
	})
}
