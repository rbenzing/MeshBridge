// Package maps serves offline map packages stored as PMTiles v3 archives.
//
// It contains four parts, all standard-library only and never touching the
// network:
//
//   - a bounded PMTiles v3 reader (Open, Reader.Tile, Reader.Validate) written
//     against https://github.com/protomaps/PMTiles/blob/main/spec/v3/spec.md;
//     every offset, length, count and decompressed size read from a file is
//     checked before use, so a hostile archive cannot cause out-of-range reads,
//     unbounded allocation or unbounded work;
//   - a Store that keeps imported packages under an application data
//     directory (the caller passes "<app data>/maps") with an atomic index;
//   - a MapLibre style generator that references only the local tile URL (no
//     glyphs, sprites or remote sources);
//   - an http.Handler (Store.Handler) serving GET {prefix}tile/{id}/{z}/{x}/{y}
//     and GET {prefix}style/{id}.
//
// Mounting: the browser host mounts Store.Handler("/api/maps/") under
// /api/maps/ behind its token check; the desktop (Wails AssetServer) mounts
// Store.Handler("/maps/") at /maps/. The prefix must be the full path prefix
// as it appears in r.URL.Path (do not wrap the handler in http.StripPrefix),
// because the style's tile URL is built from it. The tile URL is
// scheme-relative ("//host/prefix/tile/..."), so it follows whatever scheme
// the page was loaded with.
//
// Supported archives: internal compression none or gzip; tile compression none
// or gzip; tile types MVT, PNG, JPEG, WebP and AVIF; zoom 0..24. Brotli and
// zstd are rejected with ErrUnsupported because the Go standard library has
// no decoder for them.
package maps
