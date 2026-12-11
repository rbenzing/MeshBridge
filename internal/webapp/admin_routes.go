package webapp

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"github.com/rbenzing/meshbridge/internal/approval"
	"github.com/rbenzing/meshbridge/internal/audit"
	"github.com/rbenzing/meshbridge/internal/radios"
)

var errNoAudit = errors.New("audit store unavailable")

// query returns the request's query after checking that it names only
// allowed parameters (plus radio, which selects the radio session).
func query(r *http.Request, allowed ...string) (url.Values, error) {
	q := r.URL.Query()
	for k, v := range q {
		ok := k == "radio"
		for _, a := range allowed {
			ok = ok || k == a
		}
		if !ok {
			return nil, errors.New("unknown query parameter " + strconv.Quote(k))
		}
		if len(v) != 1 {
			return nil, errors.New("repeated query parameter " + strconv.Quote(k))
		}
	}
	return q, nil
}

// flag parses an optional "1"/"0" query flag.
func flag(q url.Values, k string) (bool, error) {
	switch q.Get(k) {
	case "", "0":
		return false, nil
	case "1":
		return true, nil
	}
	return false, errors.New("invalid " + k + " (use 1 or 0)")
}

// number parses an optional non-negative integer query value.
func number(q url.Values, k string) (int64, error) {
	v := q.Get(k)
	if v == "" {
		return 0, nil
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n < 0 {
		return 0, errors.New("invalid " + k)
	}
	return n, nil
}

// boundedInt parses an optional non-negative integer that fits an int
// query bound (limit, offset).
func boundedInt(q url.Values, k string) (int, error) {
	n, err := number(q, k)
	if err != nil || n > 1<<20 {
		return 0, errors.New("invalid " + k)
	}
	return int(n), nil
}

// deviceFilter resolves "device" or "current=1" (the selected radio's
// connected device) to an opaque device ID; both empty means no filter.
func deviceFilter(h *radios.Hub, e *radios.Entry, device string, current bool) (string, error) {
	if current {
		if device != "" {
			return "", errors.New("choose device or current, not both")
		}
		return h.CurrentDevice(e)
	}
	return device, nil
}

// registerAdmin adds the radio administration API (docs/ADMIN-AUDIT.md):
// the unified capability document, audit receipts, verification, redacted
// export, inventory, firmware history, deletion and retention, and the
// plan/execute steps of registered privileged operations.
func registerAdmin(api *http.ServeMux, h *radios.Hub, radio func(*http.Request) *radios.Entry) {
	store := func() (*audit.Store, error) {
		if s := h.Audit(); s != nil {
			return s, nil
		}
		return nil, errNoAudit
	}
	getRoute(api, "capabilities", func(r *http.Request) (radios.Capabilities, error) {
		q, err := query(r, "key")
		if err != nil {
			return radios.Capabilities{}, err
		}
		return h.Capabilities(radio(r), q.Get("key"))
	})
	getRoute(api, "audit/receipts", func(r *http.Request) (audit.Page, error) {
		s, err := store()
		if err != nil {
			return audit.Page{}, err
		}
		q, err := query(r, "device", "current", "operation", "outcome", "from", "to", "before", "limit", "identifiers")
		if err != nil {
			return audit.Page{}, err
		}
		var f audit.Query
		var current bool
		if current, err = flag(q, "current"); err != nil {
			return audit.Page{}, err
		}
		if f.Device, err = deviceFilter(h, radio(r), q.Get("device"), current); err != nil {
			return audit.Page{}, err
		}
		if f.Identifiers, err = flag(q, "identifiers"); err != nil {
			return audit.Page{}, err
		}
		if f.From, err = audit.ParseTime(q.Get("from")); err != nil {
			return audit.Page{}, err
		}
		if f.To, err = audit.ParseTime(q.Get("to")); err != nil {
			return audit.Page{}, err
		}
		if f.Before, err = number(q, "before"); err != nil {
			return audit.Page{}, err
		}
		if f.Limit, err = boundedInt(q, "limit"); err != nil {
			return audit.Page{}, err
		}
		f.Operation, f.Outcome = q.Get("operation"), audit.Outcome(q.Get("outcome"))
		return s.List(f)
	})
	getRoute(api, "audit/verify", func(r *http.Request) (audit.VerifyReport, error) {
		s, err := store()
		if err != nil {
			return audit.VerifyReport{}, err
		}
		if _, err = query(r); err != nil {
			return audit.VerifyReport{}, err
		}
		return s.Verify()
	})
	type exportRequest struct {
		audit.ExportRequest
		Current bool `json:"current,omitempty"`
	}
	postRoute(api, "audit/export", func(r *http.Request, v exportRequest) (audit.Export, error) {
		s, err := store()
		if err != nil {
			return audit.Export{}, err
		}
		if v.Device, err = deviceFilter(h, radio(r), v.Device, v.Current); err != nil {
			return audit.Export{}, err
		}
		return s.Export(v.ExportRequest)
	})
	type devicesResponse struct {
		Devices   []audit.Device `json:"devices"`
		LastError string         `json:"lastError,omitempty"`
	}
	getRoute(api, "audit/devices", func(r *http.Request) (devicesResponse, error) {
		s, err := store()
		if err != nil {
			return devicesResponse{}, err
		}
		q, err := query(r, "limit", "offset", "identifiers")
		if err != nil {
			return devicesResponse{}, err
		}
		n, err := boundedInt(q, "limit")
		if err != nil {
			return devicesResponse{}, err
		}
		offset, err := boundedInt(q, "offset")
		if err != nil {
			return devicesResponse{}, err
		}
		ids, err := flag(q, "identifiers")
		if err != nil {
			return devicesResponse{}, err
		}
		d, err := s.Devices(n, offset, ids)
		return devicesResponse{Devices: d, LastError: s.LastError()}, err
	})
	getRoute(api, "audit/firmware", func(r *http.Request) ([]audit.FirmwareEvent, error) {
		s, err := store()
		if err != nil {
			return nil, err
		}
		q, err := query(r, "device", "current", "before", "limit", "identifiers")
		if err != nil {
			return nil, err
		}
		current, err := flag(q, "current")
		if err != nil {
			return nil, err
		}
		device, err := deviceFilter(h, radio(r), q.Get("device"), current)
		if err != nil {
			return nil, err
		}
		before, err := number(q, "before")
		if err != nil {
			return nil, err
		}
		n, err := boundedInt(q, "limit")
		if err != nil {
			return nil, err
		}
		ids, err := flag(q, "identifiers")
		if err != nil {
			return nil, err
		}
		return s.Firmware(device, before, n, ids)
	})
	getRoute(api, "audit/retention", func(r *http.Request) (audit.Retention, error) {
		s, err := store()
		if err != nil {
			return audit.Retention{}, err
		}
		if _, err = query(r); err != nil {
			return audit.Retention{}, err
		}
		return s.Retention(), nil
	})
	postRoute(api, "audit/retention", func(r *http.Request, v audit.Retention) (audit.Retention, error) {
		s, err := store()
		if err != nil {
			return audit.Retention{}, err
		}
		return s.SetRetention(v)
	})
	type deleteRequest struct {
		Device  string `json:"device,omitempty"`
		Current bool   `json:"current,omitempty"`
		All     bool   `json:"all,omitempty"`
		Confirm bool   `json:"confirm"`
	}
	postRoute(api, "audit/delete", func(r *http.Request, v deleteRequest) (audit.Deleted, error) {
		s, err := store()
		if err != nil {
			return audit.Deleted{}, err
		}
		if !v.Confirm {
			return audit.Deleted{}, errors.New("deleting audit records requires explicit confirmation")
		}
		device, err := deviceFilter(h, radio(r), v.Device, v.Current)
		if err != nil {
			return audit.Deleted{}, err
		}
		return s.Delete(audit.DeleteRequest{Device: device, All: v.All})
	})
	type planRequest struct {
		Operation string          `json:"operation"`
		Params    json.RawMessage `json:"params,omitempty"`
	}
	postRoute(api, "admin/plan", func(r *http.Request, v planRequest) (approval.Approval, error) {
		return h.PlanOperation(radio(r), v.Operation, v.Params)
	})
	type executeRequest struct {
		Operation       string          `json:"operation"`
		Params          json.RawMessage `json:"params,omitempty"`
		Approval        string          `json:"approval"`
		Acknowledgement string          `json:"acknowledgement,omitempty"`
	}
	type executeResult struct {
		Operation string `json:"operation"`
		Result    any    `json:"result"`
	}
	postRoute(api, "admin/execute", func(r *http.Request, v executeRequest) (executeResult, error) {
		res, err := h.ExecuteOperation(radio(r), v.Operation, v.Params, v.Approval, v.Acknowledgement)
		return executeResult{Operation: v.Operation, Result: res}, err
	})
}
