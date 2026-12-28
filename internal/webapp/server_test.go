package webapp

import (
	"encoding/json"
	"github.com/rbenzing/meshbridge/internal/chat"
	"github.com/rbenzing/meshbridge/internal/radios"
	"github.com/rbenzing/meshbridge/internal/session"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAccess(t *testing.T) {
	h := Handler(new(session.Manager), "secret", "localhost", "test")
	for _, c := range []struct {
		host, token, origin string
		want                int
	}{{"localhost", "", "", 401}, {"evil", "secret", "", 403}, {"localhost", "secret", "http://evil", 403}, {"localhost", "secret", "", 200}} {
		r := httptest.NewRequest("GET", "http://"+c.host+"/api/state", nil)
		r.Header.Set("Authorization", "Bearer "+c.token)
		r.Header.Set("Origin", c.origin)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != c.want {
			t.Fatalf("%+v: %d", c, w.Code)
		}
	}
}

// A route without input must not leave the body unread: closing the connection
// would then reset it, and the client could lose the response.
func TestUnusedBodyIsRead(t *testing.T) {
	h := Handler(new(session.Manager), "secret", "localhost", "test")
	body := strings.NewReader("{}")
	r := httptest.NewRequest("POST", "http://localhost/api/disconnect", body)
	r.Header.Set("Authorization", "Bearer secret")
	h.ServeHTTP(httptest.NewRecorder(), r)
	if body.Len() != 0 {
		t.Fatalf("%d bytes were left unread", body.Len())
	}
	r.Body = nil // as made by http.NewRequest without a body
	h.ServeHTTP(httptest.NewRecorder(), r)
}

func TestMeshCoreChatAPI(t *testing.T) {
	m := new(session.Manager)
	defer m.Disconnect()
	h := Handler(m, "secret", "localhost", "test")
	call := func(method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://localhost/api/"+path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer secret")
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := call("POST", "connect", `{"kind":"simulator","protocol":"meshcore"}`); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	end := time.Now().Add(time.Second)
	for !m.Snapshot(0).Ready && time.Now().Before(end) {
		time.Sleep(time.Millisecond)
	}
	if w := call("POST", "meshcore/chat", `{"channel":0,"text":"test"}`); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if w := call("POST", "meshcore/chat", `{"channel":250,"text":"test"}`); w.Code != 400 {
		t.Fatal(w.Body.String())
	}
	if w := call("GET", "state", ""); w.Code != 200 || !strings.Contains(w.Body.String(), "radio accepted; delivery unconfirmed") {
		t.Fatal(w.Body.String())
	}
}

func TestBLELeaseAPI(t *testing.T) {
	h := radios.New(nil)
	defer h.Close()
	p, _ := radios.OpenProfiles("")
	handler := HandlerHub(h, p, "secret", "localhost", "test")
	call := func(method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://localhost/api/"+path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer secret")
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	w := call("POST", "connect", `{"kind":"ble","address":"fake","protocol":"meshtastic"}`)
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	var data map[string]string
	if e := json.Unmarshal(w.Body.Bytes(), &data); e != nil {
		t.Fatal(e)
	}
	lease := data["lease"]
	if lease == "" {
		t.Fatal("no lease")
	}
	if w = call("GET", "ble/next?lease=wrong", ""); w.Code != 400 {
		t.Fatal("wrong lease accepted")
	}
	if w = call("GET", "ble/next?lease="+lease, ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"hex"`) {
		t.Fatal(w.Body.String())
	}
	if w = call("POST", "ble/close?lease="+lease, `{}`); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if w = call("GET", "ble/next?lease="+lease, ""); w.Code != 400 {
		t.Fatal("closed lease accepted")
	}
}

func TestHistoryAPI(t *testing.T) {
	store, err := chat.Open(filepath.Join(t.TempDir(), "history.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	h := radios.NewWithHistory(nil, store)
	defer h.Close()
	p, _ := radios.OpenProfiles("")
	handler := HandlerHub(h, p, "secret", "localhost", "test")
	call := func(method, path, body string, auth bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://localhost/api/"+path, strings.NewReader(body))
		if auth {
			r.Header.Set("Authorization", "Bearer secret")
		}
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	if w := call("GET", "history", "", false); w.Code != 401 {
		t.Fatal(w.Code)
	}
	if w := call("POST", "connect", `{"kind":"simulator","protocol":"meshtastic"}`, true); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	var state struct {
		Target  chat.Target   `json:"target"`
		Ready   bool          `json:"ready"`
		Records []chat.Record `json:"records"`
	}
	for end := time.Now().Add(time.Second); time.Now().Before(end); {
		w := call("GET", "history", "", true)
		if w.Code != 200 {
			t.Fatal(w.Body.String())
		}
		if e := json.Unmarshal(w.Body.Bytes(), &state); e != nil {
			t.Fatal(e)
		}
		if state.Ready {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if !state.Ready {
		t.Fatal("not ready")
	}
	if w := call("POST", "chat", `{"to":4294967295,"channel":0,"text":"immediate"}`, true); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if w := call("POST", "disconnect", `{}`, true); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	body, _ := json.Marshal(map[string]any{"target": state.Target, "to": 4294967295, "channel": 0, "text": "offline"})
	w := call("POST", "history/queue", string(body), true)
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	var queued chat.Record
	if err = json.Unmarshal(w.Body.Bytes(), &queued); err != nil {
		t.Fatal(err)
	}
	id, _ := json.Marshal(map[string]string{"id": queued.ID})
	if w = call("POST", "history/dispatch", string(id), true); w.Code != 400 {
		t.Fatal(w.Body.String())
	}
	if w = call("POST", "radios/add", `{"id":"other"}`, true); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if w = call("POST", "history/delete?radio=other", string(id), true); w.Code != 400 {
		t.Fatal("cross-radio delete accepted", w.Body.String())
	}
	if w = call("GET", "history?q=offline", "", true); w.Code != 200 || !strings.Contains(w.Body.String(), queued.ID) {
		t.Fatal(w.Body.String())
	}
	if w = call("POST", "history/delete", string(id), true); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
}
