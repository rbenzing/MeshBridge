package webapp

import (
	"bytes"
	"context"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/rbenzing/meshbridge/internal/chat"
	"github.com/rbenzing/meshbridge/internal/maps"
	"github.com/rbenzing/meshbridge/internal/notify"
	mc "github.com/rbenzing/meshbridge/internal/protocol/meshcore"
	"github.com/rbenzing/meshbridge/internal/radios"
	"github.com/rbenzing/meshbridge/internal/session"
	"github.com/rbenzing/meshbridge/internal/transport"
	"io"
	"io/fs"
	"net/http"
	"strconv"
	"strings"
	"time"
)

//go:embed ui/*
var assets embed.FS

func Handler(m *session.Manager, token, host, version string) http.Handler {
	p, _ := radios.OpenProfiles("")
	return HandlerHub(radios.New(m), p, token, host, version)
}
func HandlerHub(h *radios.Hub, p *radios.Profiles, token, host, version string, notifications ...*notify.Service) http.Handler {
	var o Options
	if len(notifications) > 0 {
		o.Notifications = notifications[0]
	}
	return HandlerWith(h, p, token, host, version, o)
}

// Options are the optional services of HandlerWith.
type Options struct {
	Notifications *notify.Service
	Maps          *maps.Store // offline map packages; nil disables the maps API
}

func HandlerWith(h *radios.Hub, p *radios.Profiles, token, host, version string, opts Options) http.Handler {
	radio := func(r *http.Request) *radios.Entry { return r.Context().Value(radioKey{}).(*radios.Entry) }
	mux := http.NewServeMux()
	ui, _ := fs.Sub(assets, "ui")
	mux.Handle("/", http.FileServer(http.FS(ui)))
	api := http.NewServeMux()
	if n := opts.Notifications; n != nil {
		api.HandleFunc("GET /api/notifications", func(w http.ResponseWriter, r *http.Request) { respond(w, n.Status(), nil) })
		api.HandleFunc("POST /api/notifications", func(w http.ResponseWriter, r *http.Request) {
			var v struct {
				Enabled *bool `json:"enabled"`
			}
			e := decode(w, r, &v)
			if e == nil {
				if v.Enabled == nil {
					e = errors.New("explicit notification preference required")
				} else {
					e = n.Enable(*v.Enabled)
				}
			}
			respond(w, n.Status(), e)
		})
	}

	if store := h.History(); store != nil {
		api.HandleFunc("GET /api/history/unread", func(w http.ResponseWriter, r *http.Request) { respond(w, store.UnreadSummary(), nil) })
		api.HandleFunc("GET /api/history", func(w http.ResponseWriter, r *http.Request) {
			e := radio(r)
			t, ready, err := h.HistoryTarget(e)
			if err != nil {
				respond(w, nil, err)
				return
			}
			q := r.URL.Query()
			limit, _ := strconv.Atoi(q.Get("limit"))
			before, _ := strconv.Atoi(q.Get("before"))
			items, next, unread := store.List(e.ID, q.Get("q"), q.Get("conversation"), currentTarget(r, t), limit, before)
			respond(w, map[string]any{"target": t, "ready": ready, "records": items, "next": next, "unread": unread, "conversations": store.Conversations(e.ID)}, nil)
		})
		api.HandleFunc("GET /api/history/conversations", func(w http.ResponseWriter, r *http.Request) {
			e := radio(r)
			t, ready, err := h.HistoryTarget(e)
			if err != nil {
				respond(w, nil, err)
				return
			}
			conversations, hidden := store.Summaries(e.ID, currentTarget(r, t))
			respond(w, map[string]any{"target": t, "ready": ready, "conversations": conversations, "hidden": hidden}, nil)
		})
		api.HandleFunc("POST /api/history/queue", func(w http.ResponseWriter, r *http.Request) {
			var v struct {
				Target chat.Target `json:"target"`
				chat.Draft
			}
			err := decode(w, r, &v)
			var item chat.Record
			if err == nil {
				item, err = h.Queue(radio(r), v.Target, v.Draft)
			}
			respond(w, item, err)
		})
		api.HandleFunc("POST /api/history/dispatch", func(w http.ResponseWriter, r *http.Request) {
			var v struct {
				ID string `json:"id"`
			}
			err := decode(w, r, &v)
			if err == nil {
				err = h.Dispatch(radio(r), v.ID)
			}
			respond(w, nil, err)
		})
		api.HandleFunc("POST /api/history/read", func(w http.ResponseWriter, r *http.Request) {
			var v struct {
				IDs []string `json:"ids"`
			}
			err := decode(w, r, &v)
			if err == nil {
				err = store.MarkRead(radio(r).ID, v.IDs)
			}
			respond(w, nil, err)
		})
		api.HandleFunc("POST /api/history/delete", func(w http.ResponseWriter, r *http.Request) {
			var v struct {
				ID string `json:"id"`
			}
			err := decode(w, r, &v)
			if err == nil {
				err = store.Delete(radio(r).ID, v.ID)
			}
			respond(w, nil, err)
		})
	}
	api.HandleFunc("POST /api/settings/backup", func(w http.ResponseWriter, r *http.Request) {
		var v radios.SettingsBackupRequest
		if e := decode(w, r, &v); e != nil {
			respond(w, nil, e)
			return
		}
		b, e := h.BackupSettings(radio(r), v)
		respond(w, b, e)
	})
	postRoute(api, "settings/restore", func(r *http.Request, v radios.SettingsRestoreRequest) (radios.SettingsPreview, error) {
		return h.RestoreSettings(radio(r), v)
	})
	api.HandleFunc("GET /api/settings/report", func(w http.ResponseWriter, r *http.Request) {
		v, e := h.ConfigurationReport(radio(r))
		respond(w, v, e)
	})
	api.HandleFunc("GET /api/meshcore/contacts", func(w http.ResponseWriter, r *http.Request) { v, e := h.CoreContacts(radio(r), nil); respond(w, v, e) })
	api.HandleFunc("POST /api/meshcore/contacts/set", func(w http.ResponseWriter, r *http.Request) {
		var change mc.ContactChange
		if e := decode(w, r, &change); e != nil {
			respond(w, nil, e)
			return
		}
		v, e := h.CoreContacts(radio(r), &change)
		respond(w, v, e)
	})
	api.HandleFunc("GET /api/meshcore/device", func(w http.ResponseWriter, r *http.Request) {
		v, e := h.CoreDeviceSettings(radio(r), nil)
		respond(w, v, e)
	})
	api.HandleFunc("POST /api/meshcore/device/set", func(w http.ResponseWriter, r *http.Request) {
		var v mc.DeviceChange
		if e := decode(w, r, &v); e != nil {
			respond(w, nil, e)
			return
		}
		info, e := h.CoreDeviceSettings(radio(r), &v)
		respond(w, info, e)
	})
	api.HandleFunc("GET /api/meshcore/channel", func(w http.ResponseWriter, r *http.Request) {
		index, e := strconv.ParseUint(r.URL.Query().Get("index"), 10, 8)
		if e != nil {
			respond(w, nil, errors.New("invalid channel index"))
			return
		}
		v, e := h.CoreChannel(radio(r), byte(index))
		respond(w, v, e)
	})
	api.HandleFunc("POST /api/meshcore/channel/set", func(w http.ResponseWriter, r *http.Request) {
		var v struct {
			Identity string `json:"identity"`
			mc.ChannelChange
		}
		e := decode(w, r, &v)
		if e != nil {
			respond(w, nil, e)
			return
		}
		info, e := h.CoreSetChannel(radio(r), v.Identity, v.ChannelChange)
		respond(w, info, e)
	})
	registerMeshCoreAdmin(api, h, radio)
	registerMeshtasticAdmin(api, h, radio)
	registerObserve(api, h, radio)
	registerMaps(api, opts.Maps)
	registerAdmin(api, h, radio)
	registerMeshtasticMaintenance(api, h, radio)
	registerMeshCoreMaintenance(api, h, radio)
	registerDiagnostics(api, h, version)
	api.HandleFunc("POST /api/meshcore/chat", func(w http.ResponseWriter, r *http.Request) {
		var s struct {
			Peer    string `json:"peer"`
			Channel *byte  `json:"channel"`
			Text    string `json:"text"`
		}
		e := decode(w, r, &s)
		if e == nil {
			if h.History() != nil {
				e = h.Submit(radio(r), "meshcore", chat.Draft{Peer: s.Peer, Channel: s.Channel, Text: s.Text})
			} else {
				e = radio(r).Manager.CoreChat(s.Peer, s.Channel, s.Text)
			}
		}
		respond(w, nil, e)
	})
	api.HandleFunc("POST /api/chat", func(w http.ResponseWriter, r *http.Request) {
		var s struct {
			To      uint32 `json:"to"`
			Channel uint8  `json:"channel"`
			Text    string `json:"text"`
		}
		e := decode(w, r, &s)
		if e == nil {
			if h.History() != nil {
				ch := byte(s.Channel)
				e = h.Submit(radio(r), "meshtastic", chat.Draft{To: s.To, Channel: &ch, Text: s.Text})
			} else {
				e = radio(r).Manager.Chat(s.To, s.Channel, s.Text)
			}
		}
		respond(w, nil, e)
	})
	api.HandleFunc("GET /api/devices", func(w http.ResponseWriter, r *http.Request) {
		d, e := transport.Discover(r.Context())
		respond(w, d, e)
	})
	api.HandleFunc("GET /api/state", func(w http.ResponseWriter, r *http.Request) {
		after, _ := strconv.ParseUint(r.URL.Query().Get("after"), 10, 64)
		respond(w, radio(r).Manager.Snapshot(after), nil)
	})
	api.HandleFunc("GET /api/version", func(w http.ResponseWriter, r *http.Request) { respond(w, map[string]string{"version": version}, nil) })
	api.HandleFunc("POST /api/connect", func(w http.ResponseWriter, r *http.Request) {
		var s struct {
			transport.Spec
			Auto bool `json:"auto"`
		}
		if e := decode(w, r, &s); e != nil {
			respond(w, nil, e)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), transport.OpenTimeout(s.Kind))
		defer cancel()
		e := h.Connect(ctx, radio(r), s.Spec, s.Auto)
		if e == nil && s.Kind == "ble" {
			b, err := radio(r).BLE()
			if err != nil {
				respond(w, nil, err)
				return
			}
			respond(w, map[string]string{"lease": b.ID()}, nil)
			return
		}
		respond(w, nil, e)
	})
	api.HandleFunc("POST /api/disconnect", func(w http.ResponseWriter, r *http.Request) { respond(w, nil, h.Disconnect(radio(r))) })
	api.HandleFunc("POST /api/send", func(w http.ResponseWriter, r *http.Request) {
		var s struct {
			Text string `json:"text"`
			Hex  bool   `json:"hex"`
		}
		e := decode(w, r, &s)
		data := []byte(s.Text)
		if e == nil && s.Hex {
			data, e = hex.DecodeString(strings.Join(strings.Fields(s.Text), ""))
		}
		if e == nil {
			e = radio(r).Manager.Send(data)
		}
		respond(w, nil, e)
	})
	api.HandleFunc("GET /api/radios", func(w http.ResponseWriter, r *http.Request) { respond(w, h.List(), nil) })
	api.HandleFunc("POST /api/radios/add", func(w http.ResponseWriter, r *http.Request) {
		var v struct {
			ID string `json:"id"`
		}
		e := decode(w, r, &v)
		if e == nil {
			e = h.Add(v.ID)
		}
		respond(w, nil, e)
	})
	api.HandleFunc("POST /api/radios/remove", func(w http.ResponseWriter, r *http.Request) { respond(w, nil, h.Remove(radio(r))) })
	api.HandleFunc("GET /api/profiles", func(w http.ResponseWriter, r *http.Request) { respond(w, p.List(), nil) })
	api.HandleFunc("POST /api/profiles/save", func(w http.ResponseWriter, r *http.Request) {
		var v radios.Profile
		e := decode(w, r, &v)
		if e == nil {
			e = p.Save(v)
		}
		respond(w, nil, e)
	})
	api.HandleFunc("POST /api/profiles/delete", func(w http.ResponseWriter, r *http.Request) {
		var v struct {
			Name string `json:"name"`
		}
		e := decode(w, r, &v)
		if e == nil {
			e = p.Delete(v.Name)
		}
		respond(w, nil, e)
	})
	// Native (OS) Bluetooth discovery. Connecting uses POST /api/connect with
	// kind "ble-native"; these routes never open a GATT connection.
	scanner := bleScanner()
	api.HandleFunc("GET /api/ble/scan", func(w http.ResponseWriter, r *http.Request) { respond(w, scanner.Status(), nil) })
	api.HandleFunc("POST /api/ble/scan/start", func(w http.ResponseWriter, r *http.Request) {
		var v struct {
			Seconds int `json:"seconds"`
		}
		e := decode(w, r, &v)
		if e == nil {
			e = scanner.Start(time.Duration(v.Seconds) * time.Second)
		}
		if e != nil {
			respond(w, nil, e)
			return
		}
		respond(w, scanner.Status(), nil)
	})
	api.HandleFunc("POST /api/ble/scan/cancel", func(w http.ResponseWriter, r *http.Request) {
		var v struct{}
		if e := decode(w, r, &v); e != nil {
			respond(w, nil, e)
			return
		}
		respond(w, scanner.Cancel(), nil)
	})
	api.HandleFunc("GET /api/ble/next", func(w http.ResponseWriter, r *http.Request) {
		b, e := checkedBLE(radio(r), r)
		if e != nil {
			respond(w, nil, e)
			return
		}
		data, e := b.Next()
		out := hex.EncodeToString(data)
		clear(data) // delivered: the queued copy may hold a login password
		respond(w, map[string]string{"hex": out}, e)
	})
	api.HandleFunc("POST /api/ble/push", func(w http.ResponseWriter, r *http.Request) {
		var v struct {
			Hex string `json:"hex"`
		}
		e := decode(w, r, &v)
		if e == nil {
			var b *transport.BLELink
			b, e = checkedBLE(radio(r), r)
			if e == nil {
				var data []byte
				data, e = hex.DecodeString(v.Hex)
				if e == nil {
					e = b.Push(data)
				}
			}
		}
		respond(w, nil, e)
	})
	api.HandleFunc("POST /api/ble/close", func(w http.ResponseWriter, r *http.Request) {
		b, e := checkedBLE(radio(r), r)
		if e == nil {
			e = b.Close()
		}
		respond(w, nil, e)
	})
	mux.Handle("/api/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) != 1 {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+host {
			http.Error(w, "Invalid origin", http.StatusForbidden)
			return
		}
		e, err := h.Get(r.URL.Query().Get("radio"))
		if err != nil {
			respond(w, nil, err)
			return
		}
		api.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), radioKey{}, e)))
		// A route without input leaves the body unread. Closing the connection then would reset it, and the client
		// could lose the response.
		if r.Body != nil { // nil only for requests made in this process
			_, _ = io.CopyN(io.Discard, r.Body, maxUnreadBody)
		}
	}))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host {
			http.Error(w, "Invalid host", http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; connect-src 'self'; object-src 'none'; frame-ancestors 'none'; base-uri 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		mux.ServeHTTP(w, r)
	})
}

// maxUnreadBody bounds what is read of a request body that its route did not use.
const maxUnreadBody = 64 << 10

// LongRoutes are API paths (without "/api/") that wait for a reply relayed from
// a remote mesh node. The protocol client bounds each at about 150 s
// (meshcore remoteOpWait); every other route keeps the server's default.
var LongRoutes = map[string]bool{
	"meshcore/remote/login": true, "meshcore/remote/status": true, "meshcore/remote/telemetry": true,
	"meshcore/remote/get": true, "meshcore/remote/set": true, "meshcore/remote/password": true,
	// Meshtastic settings writes wait for the radio to reboot and reconnect
	// (session.DefaultRebootWait); backup and restore read every section.
	"meshtastic/section/set": true, "meshtastic/display/set": true, "meshtastic/config/set": true,
	"meshtastic/backup": true, "meshtastic/restore": true, "settings/restore": true,
	// These wait for a reply relayed across the mesh (session.TracerouteTimeout).
	"observe/traceroute": true, "meshtastic/request-user": true,
	// A privileged operation may restart the radio and wait for it to return.
	"admin/execute": true,
	// Meshtastic remote node administration waits on replies over the mesh.
	"meshtastic/remote/state": true, "meshtastic/remote/section": true, "meshtastic/remote/plan": true, "meshtastic/remote/set": true,
	"meshcore/remote/clear-stats": true,
}

// LongRouteTimeout bounds a long route's handler; callers (HTTP write deadline,
// in-process bridge) allow LongRouteTimeout plus LongRouteGrace.
const (
	LongRouteTimeout = 160 * time.Second
	LongRouteGrace   = 5 * time.Second
)

// bounded runs a long remote operation under a per-route deadline. On expiry
// the operation may still complete on the radio; the caller must refresh.
func bounded[T any](w http.ResponseWriter, r *http.Request, d time.Duration, f func() (T, error)) (T, error) {
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(d + LongRouteGrace)) // unsupported writers (tests) keep defaults
	ctx, cancel := context.WithTimeout(r.Context(), d)
	defer cancel()
	type result struct {
		v T
		e error
	}
	ch := make(chan result, 1)
	go func() { v, e := f(); ch <- result{v, e} }()
	select {
	case x := <-ch:
		return x.v, x.e
	case <-ctx.Done():
		var zero T
		return zero, errors.New("remote operation timed out; outcome uncertain, refresh before retrying")
	}
}

func getRoute[R any](api *http.ServeMux, path string, f func(*http.Request) (R, error)) {
	api.HandleFunc("GET /api/"+path, func(w http.ResponseWriter, r *http.Request) { v, e := f(r); respond(w, v, e) })
}
func postRoute[T, R any](api *http.ServeMux, path string, f func(*http.Request, T) (R, error)) {
	api.HandleFunc("POST /api/"+path, func(w http.ResponseWriter, r *http.Request) {
		var body T
		if e := decode(w, r, &body); e != nil {
			respond(w, nil, e)
			return
		}
		if LongRoutes[path] {
			v, e := bounded(w, r, LongRouteTimeout, func() (R, error) { return f(r, body) })
			respond(w, v, e)
			return
		}
		v, e := f(r, body)
		respond(w, v, e)
	})
}

type okResult struct {
	OK bool `json:"ok"`
}

func ok(e error) (okResult, error) { return okResult{e == nil}, e }

// registerMeshCoreAdmin adds the MeshCore local and remote administration API.
// Writes carry identity, confirm and expected values, checked against fresh
// firmware state by the protocol client. Remote passwords are never echoed.
func registerMeshCoreAdmin(api *http.ServeMux, h *radios.Hub, radio func(*http.Request) *radios.Entry) {
	q := func(r *http.Request, k string) string { return r.URL.Query().Get(k) }
	getRoute(api, "meshcore/capabilities", func(r *http.Request) (mc.Capabilities, error) { return h.CoreCapabilities(radio(r)) })
	getRoute(api, "meshcore/tuning", func(r *http.Request) (mc.Tuning, error) { return h.CoreTuning(radio(r), nil) })
	postRoute(api, "meshcore/tuning/set", func(r *http.Request, v mc.TuningChange) (mc.Tuning, error) { return h.CoreTuning(radio(r), &v) })
	getRoute(api, "meshcore/autoadd", func(r *http.Request) (mc.AutoAddConfig, error) { return h.CoreAutoAdd(radio(r), nil) })
	postRoute(api, "meshcore/autoadd/set", func(r *http.Request, v mc.AutoAddChange) (mc.AutoAddConfig, error) {
		return h.CoreAutoAdd(radio(r), &v)
	})
	getRoute(api, "meshcore/customvars", func(r *http.Request) ([]mc.CustomVar, error) { return h.CoreCustomVars(radio(r), nil) })
	postRoute(api, "meshcore/customvars/set", func(r *http.Request, v mc.CustomVarChange) ([]mc.CustomVar, error) {
		return h.CoreCustomVars(radio(r), &v)
	})
	getRoute(api, "meshcore/radio-options", func(r *http.Request) (mc.RadioOptions, error) { return h.CoreRadioOptions(radio(r), nil) })
	postRoute(api, "meshcore/radio-options/set", func(r *http.Request, v mc.RadioOptionsChange) (mc.RadioOptions, error) {
		return h.CoreRadioOptions(radio(r), &v)
	})
	getRoute(api, "meshcore/diagnostics", func(r *http.Request) (mc.Diagnostics, error) { return h.CoreDiagnostics(radio(r)) })
	getRoute(api, "meshcore/telemetry", func(r *http.Request) (mc.Telemetry, error) { return h.CoreSelfTelemetry(radio(r)) })
	postRoute(api, "meshcore/advert", func(r *http.Request, v mc.AdvertRequest) (okResult, error) { return ok(h.CoreSendAdvert(radio(r), v)) })
	getRoute(api, "meshcore/contact", func(r *http.Request) (mc.ContactDetail, error) { return h.CoreContactDetail(radio(r), q(r, "key")) })
	postRoute(api, "meshcore/contact/operation", func(r *http.Request, v mc.ContactOperation) (mc.ContactDetail, error) {
		return h.CoreContactOperation(radio(r), v)
	})
	getRoute(api, "meshcore/contact/export", func(r *http.Request) (map[string]string, error) {
		v, e := h.CoreExportContact(radio(r), q(r, "identity"), q(r, "key"))
		return map[string]string{"advert": v}, e
	})
	getRoute(api, "meshcore/remote/capabilities", func(r *http.Request) (mc.RemoteCapabilities, error) {
		return h.CoreRemoteCapabilities(radio(r), q(r, "key"))
	})
	getRoute(api, "meshcore/remote/sessions", func(r *http.Request) ([]mc.RemoteSession, error) { return h.CoreRemoteSessions(radio(r)) })
	getRoute(api, "meshcore/remote/settings", func(r *http.Request) ([]mc.RemoteSettingSpec, error) { return mc.RemoteSettings(), nil })
	postRoute(api, "meshcore/remote/login", func(r *http.Request, v mc.RemoteLoginRequest) (mc.RemoteSession, error) {
		return h.CoreRemoteLogin(radio(r), v)
	})
	postRoute(api, "meshcore/remote/logout", func(r *http.Request, v mc.RemoteRequest) (okResult, error) {
		return ok(h.CoreRemoteLogout(radio(r), v))
	})
	postRoute(api, "meshcore/remote/status", func(r *http.Request, v mc.RemoteRequest) (mc.RemoteStatus, error) {
		return h.CoreRemoteStatus(radio(r), v)
	})
	postRoute(api, "meshcore/remote/telemetry", func(r *http.Request, v mc.RemoteRequest) (mc.Telemetry, error) {
		return h.CoreRemoteTelemetry(radio(r), v)
	})
	postRoute(api, "meshcore/remote/get", func(r *http.Request, v mc.RemoteGetRequest) (mc.RemoteValue, error) {
		return h.CoreRemoteGet(radio(r), v)
	})
	postRoute(api, "meshcore/remote/set", func(r *http.Request, v mc.RemoteSetRequest) (mc.RemoteValue, error) {
		return h.CoreRemoteSet(radio(r), v)
	})
	postRoute(api, "meshcore/remote/password", func(r *http.Request, v mc.RemotePasswordRequest) (okResult, error) {
		return ok(h.CoreRemotePassword(radio(r), v))
	})
}

func checkedBLE(e *radios.Entry, r *http.Request) (*transport.BLELink, error) {
	b, err := e.BLE()
	if err != nil {
		return nil, err
	}
	if subtle.ConstantTimeCompare([]byte(b.ID()), []byte(r.URL.Query().Get("lease"))) != 1 {
		return nil, errors.New("invalid BLE lease")
	}
	return b, nil
}

type radioKey struct{}

// bleScanner is the process-wide OS scanner; tests substitute a fake backend.
var bleScanner = transport.DefaultBLEScanner

// currentTarget is the filter of the history routes: with current=1 only
// records of the radio's verified target, otherwise every record (nil).
func currentTarget(r *http.Request, t chat.Target) *chat.Target {
	if r.URL.Query().Get("current") == "1" && t.Valid() {
		return &t
	}
	return nil
}
func decode(w http.ResponseWriter, r *http.Request, out any) error {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		return errors.New("expected JSON")
	}
	limit := int64(16384)
	if r.URL.Path == "/api/settings/restore" || r.URL.Path == "/api/meshtastic/restore" {
		limit = 65536
	}
	// Read into a buffer this handler owns so it can be cleared: bodies may carry
	// a remote login password or channel secret.
	body, e := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	defer clear(body)
	if e != nil {
		return e
	}
	d := json.NewDecoder(bytes.NewReader(body))
	d.DisallowUnknownFields()
	if e := d.Decode(out); e != nil {
		return e
	}
	if e := d.Decode(new(any)); e != io.EOF {
		return errors.New("unexpected trailing JSON")
	}
	return nil
}
func respond(w http.ResponseWriter, data any, e error) {
	w.Header().Set("Content-Type", "application/json")
	if e != nil {
		w.WriteHeader(400)
		// An operation whose receipt could not be finalised reports both
		// facts: its outcome (with its result when it succeeded) and the
		// receipt error.
		var re *radios.ReceiptError
		if errors.As(e, &re) {
			body := map[string]any{"error": e.Error(), "receiptError": true, "outcome": re.Outcome}
			if re.Op == nil && data != nil {
				body["result"] = data
			}
			json.NewEncoder(w).Encode(body)
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"error": e.Error()})
		return
	}
	if data == nil {
		data = map[string]bool{"ok": true}
	}
	json.NewEncoder(w).Encode(data)
}
