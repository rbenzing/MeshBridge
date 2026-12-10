package webapp

import (
	"context"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/rbenzing/meshbridge/internal/chat"
	"github.com/rbenzing/meshbridge/internal/notify"
	mc "github.com/rbenzing/meshbridge/internal/protocol/meshcore"
	mt "github.com/rbenzing/meshbridge/internal/protocol/meshtastic"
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
	radio := func(r *http.Request) *radios.Entry { return r.Context().Value(radioKey{}).(*radios.Entry) }
	mux := http.NewServeMux()
	ui, _ := fs.Sub(assets, "ui")
	mux.Handle("/", http.FileServer(http.FS(ui)))
	api := http.NewServeMux()
	if len(notifications) > 0 && notifications[0] != nil {
		n := notifications[0]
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
			var filter *chat.Target
			if q.Get("current") == "1" && t.Valid() {
				filter = &t
			}
			items, next, unread := store.List(e.ID, q.Get("q"), q.Get("conversation"), filter, limit, before)
			respond(w, map[string]any{"target": t, "ready": ready, "records": items, "next": next, "unread": unread, "conversations": store.Conversations(e.ID)}, nil)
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
	api.HandleFunc("GET /api/meshtastic/config", func(w http.ResponseWriter, r *http.Request) {
		v, e := h.LocalConfig(radio(r), r.URL.Query().Get("section"), nil)
		respond(w, v, e)
	})
	api.HandleFunc("POST /api/meshtastic/config/set", func(w http.ResponseWriter, r *http.Request) {
		var edit mt.LocalConfigEdit
		if e := decode(w, r, &edit); e != nil {
			respond(w, nil, e)
			return
		}
		v, e := h.LocalConfig(radio(r), edit.Section, &edit)
		respond(w, v, e)
	})
	api.HandleFunc("GET /api/meshtastic/display", func(w http.ResponseWriter, r *http.Request) {
		v, e := h.DisplaySettings(radio(r), nil)
		respond(w, v, e)
	})
	api.HandleFunc("POST /api/meshtastic/display/set", func(w http.ResponseWriter, r *http.Request) {
		var edit mt.DisplayEdit
		if e := decode(w, r, &edit); e != nil {
			respond(w, nil, e)
			return
		}
		v, e := h.DisplaySettings(radio(r), &edit)
		respond(w, v, e)
	})
	api.HandleFunc("POST /api/settings/backup", func(w http.ResponseWriter, r *http.Request) {
		var v radios.SettingsBackupRequest
		if e := decode(w, r, &v); e != nil {
			respond(w, nil, e)
			return
		}
		b, e := h.BackupSettings(radio(r), v)
		respond(w, b, e)
	})
	api.HandleFunc("POST /api/settings/restore", func(w http.ResponseWriter, r *http.Request) {
		var v radios.SettingsRestoreRequest
		if e := decode(w, r, &v); e != nil {
			respond(w, nil, e)
			return
		}
		b, e := h.RestoreSettings(radio(r), v)
		respond(w, b, e)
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
		respond(w, map[string]string{"hex": hex.EncodeToString(data)}, e)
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
			http.Error(w, "Unauthorized", 401)
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+host {
			http.Error(w, "Invalid origin", 403)
			return
		}
		e, err := h.Get(r.URL.Query().Get("radio"))
		if err != nil {
			respond(w, nil, err)
			return
		}
		api.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), radioKey{}, e)))
	}))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host {
			http.Error(w, "Invalid host", 403)
			return
		}
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; connect-src 'self'; object-src 'none'; frame-ancestors 'none'; base-uri 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		mux.ServeHTTP(w, r)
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

func decode(w http.ResponseWriter, r *http.Request, out any) error {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		return errors.New("expected JSON")
	}
	limit := int64(16384)
	if r.URL.Path == "/api/settings/restore" {
		limit = 65536
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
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
		json.NewEncoder(w).Encode(map[string]string{"error": e.Error()})
		return
	}
	if data == nil {
		data = map[string]bool{"ok": true}
	}
	json.NewEncoder(w).Encode(data)
}
