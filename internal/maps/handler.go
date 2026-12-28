package maps

import (
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
)

// Handler serves, for GET requests only:
//
//	{prefix}tile/{id}/{z}/{x}/{y}  tile bytes; 204 when the package has no such tile
//	{prefix}style/{ids}            MapLibre style JSON pointing at the tile route; several
//	                               packages, separated by commas, are drawn as one map
//
// prefix is the full path prefix seen in r.URL.Path ("/api/maps/" in the
// browser host, "/maps/" in the desktop AssetServer); a missing trailing
// slash is added. Malformed or out-of-range coordinates get 400, unknown
// packages or paths 404, other methods 405.
func (s *Store) Handler(prefix string) http.Handler { return s.handler(prefix, false) }

// DecodedHandler is Handler for an in-process WebView host (the desktop
// AssetServer): gzip tiles are decompressed before they are served, because
// WebView2 does not apply Content-Encoding to responses the host supplies and
// MapLibre would receive gzip bytes it cannot parse. A tile that would
// decompress past MaxDecodedTileBytes, or is not valid gzip, gets 500.
func (s *Store) DecodedHandler(prefix string) http.Handler { return s.handler(prefix, true) }

func (s *Store) handler(prefix string, decode bool) http.Handler {
	if !strings.HasSuffix(prefix, "/") {
		prefix += "/"
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		rest, ok := strings.CutPrefix(r.URL.Path, prefix)
		parts := strings.Split(rest, "/")
		switch {
		case ok && len(parts) == 5 && parts[0] == "tile":
			s.serveTile(w, parts[1], parts[2], parts[3], parts[4], decode)
		case ok && len(parts) == 2 && parts[0] == "style":
			// Scheme-relative: the page's own scheme applies (http in the browser
			// host and WebView2, a custom scheme on other Wails platforms).
			s.serveStyle(w, strings.Split(parts[1], ","), func(id string) string {
				return "//" + r.Host + prefix + "tile/" + id + "/{z}/{x}/{y}"
			})
		default:
			http.NotFound(w, r)
		}
	})
}

func (s *Store) serveTile(w http.ResponseWriter, id, zs, xs, ys string, decode bool) {
	z, zerr := parseCoord(zs, 8)
	x, xerr := parseCoord(xs, 32)
	y, yerr := parseCoord(ys, 32)
	if zerr != nil || xerr != nil || yerr != nil {
		http.Error(w, "malformed tile coordinates", http.StatusBadRequest)
		return
	}
	var (
		data  []byte
		found bool
		h     Header
	)
	err := s.withPackage(id, func(op *openPackage) error {
		var err error
		h = op.reader.Header()
		data, found, err = op.reader.Tile(uint8(z), uint32(x), uint32(y))
		if err == nil && found && decode && h.TileCompression == CompressionGzip {
			data, err = decompress(data, CompressionGzip, MaxDecodedTileBytes)
		}
		return err
	})
	switch {
	case errors.Is(err, ErrPackageNotFound), errors.Is(err, ErrClosed):
		http.Error(w, "unknown map package", http.StatusNotFound)
		return
	case errors.Is(err, ErrOutOfRange):
		http.Error(w, "tile coordinates out of range", http.StatusBadRequest)
		return
	case err != nil:
		log.Printf("maps: package %s tile %d/%d/%d: %v", id, z, x, y, err)
		http.Error(w, "tile read failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if !found {
		w.WriteHeader(http.StatusNoContent) // MapLibre renders 204 as an empty tile
		return
	}
	w.Header().Set("Content-Type", h.TileType.ContentType())
	if h.TileCompression == CompressionGzip && !decode {
		w.Header().Set("Content-Encoding", "gzip")
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Write(data)
}

func (s *Store) serveStyle(w http.ResponseWriter, ids []string, tileURL func(id string) string) {
	style, err := s.Style(ids, tileURL)
	switch {
	case errors.Is(err, ErrPackageNotFound), errors.Is(err, ErrClosed):
		http.Error(w, "unknown map package", http.StatusNotFound)
		return
	case err != nil:
		log.Printf("maps: packages %s style: %v", strings.Join(ids, ","), err)
		http.Error(w, "style generation failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Length", strconv.Itoa(len(style)))
	w.Write(style)
}

// parseCoord accepts only plain decimal digits that fit in bits.
func parseCoord(s string, bits int) (uint64, error) {
	if s == "" || strings.TrimLeft(s, "0123456789") != "" {
		return 0, strconv.ErrSyntax
	}
	return strconv.ParseUint(s, 10, bits)
}
