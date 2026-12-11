package webapp

import (
	"net/http"

	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
	"github.com/rbenzing/meshbridge/internal/radios"
	"github.com/rbenzing/meshbridge/internal/session"
)

// registerMeshtasticAdmin adds the Meshtastic settings API. Reads redact
// secrets unless "secrets=1" is given. Writes carry the local node number,
// the revision and expected values of a fresh read, confirm and
// confirmReboot; they return only after the radio rebooted, reconnected and a
// readback matched.
func registerMeshtasticAdmin(api *http.ServeMux, h *radios.Hub, radio func(*http.Request) *radios.Entry) {
	secrets := func(r *http.Request) bool { return r.URL.Query().Get("secrets") == "1" }
	getRoute(api, "meshtastic/sections", func(*http.Request) ([]mt.SectionInfo, error) { return mt.Sections(), nil })
	getRoute(api, "meshtastic/section", func(r *http.Request) (session.MeshtasticSection, error) {
		return h.MeshtasticSection(radio(r), r.URL.Query().Get("section"), secrets(r))
	})
	getRoute(api, "meshtastic/channels", func(r *http.Request) ([]session.MeshtasticSection, error) {
		return h.MeshtasticChannels(radio(r), secrets(r))
	})
	postRoute(api, "meshtastic/section/set", func(r *http.Request, v session.MeshtasticEdit) (session.MeshtasticEditResult, error) {
		return h.EditMeshtastic(radio(r), v)
	})
	getRoute(api, "meshtastic/config", func(r *http.Request) (mt.LocalConfig, error) {
		return h.LocalConfig(radio(r), r.URL.Query().Get("section"), nil)
	})
	postRoute(api, "meshtastic/config/set", func(r *http.Request, v mt.LocalConfigEdit) (mt.LocalConfig, error) {
		return h.LocalConfig(radio(r), v.Section, &v)
	})
	getRoute(api, "meshtastic/display", func(r *http.Request) (mt.DisplaySettings, error) { return h.DisplaySettings(radio(r), nil) })
	postRoute(api, "meshtastic/display/set", func(r *http.Request, v mt.DisplayEdit) (mt.DisplaySettings, error) {
		return h.DisplaySettings(radio(r), &v)
	})
	postRoute(api, "meshtastic/backup", func(r *http.Request, v radios.MeshtasticBackupRequest) (radios.SettingsBundle, error) {
		return h.BackupMeshtastic(radio(r), v)
	})
	postRoute(api, "meshtastic/restore", func(r *http.Request, v radios.MeshtasticRestoreRequest) (radios.MeshtasticRestorePreview, error) {
		return h.RestoreMeshtastic(radio(r), v)
	})
}
