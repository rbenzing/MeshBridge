#!/usr/bin/env python3
"""Regenerate (or check) the Go bindings for the vendored Meshtastic protobufs.

The script is deliberately strict so that the checked-in output is reproducible:
  * protoc must report exactly PROTOC_VERSION,
  * protoc-gen-go must report exactly the google.golang.org/protobuf version in go.mod,
  * every vendored .proto file must match the SHA256 recorded in PROVENANCE,
  * the upstream go_package option is overridden with fixed M flags, and
  * output is written to a temporary directory first, then compared/copied.

Usage:
  python scripts/gen_meshtastic_proto.py --protoc PATH --protoc-gen-go PATH [--check]

--check regenerates into a temporary directory and fails (exit 1) if the result
differs from the checked-in files instead of writing them.
"""

import argparse
import hashlib
import os
import pathlib
import re
import shutil
import subprocess
import sys
import tempfile

ROOT = pathlib.Path(__file__).resolve().parent.parent
MODULE = "github.com/rbenzing/meshbridge"
PROTO_ROOT = ROOT / "third_party" / "meshtastic-protobufs"
OUT_REL = "internal/protocol/meshtastic/meshpb"
GO_PACKAGE = MODULE + "/" + OUT_REL
PROTOC_VERSION = "libprotoc 37.0"
PROTOBUF_GO_MODULE = "google.golang.org/protobuf"


def fail(msg):
    print("gen_meshtastic_proto: " + msg, file=sys.stderr)
    sys.exit(2)


def tool_version(path):
    r = subprocess.run([path, "--version"], capture_output=True, text=True, check=False)
    if r.returncode != 0:
        fail(f"{path} --version failed: {r.stderr.strip()}")
    return r.stdout.strip()


def gomod_protobuf_version():
    text = (ROOT / "go.mod").read_text(encoding="utf-8")
    m = re.search(r"^\s*(?:require\s+)?" + re.escape(PROTOBUF_GO_MODULE) + r"\s+(v\S+)", text, re.M)
    if not m:
        fail("go.mod does not require " + PROTOBUF_GO_MODULE)
    return m.group(1)


def provenance_hashes():
    hashes = {}
    for line in (PROTO_ROOT / "PROVENANCE").read_text(encoding="utf-8").splitlines():
        m = re.fullmatch(r"([0-9a-f]{64})  (\S+)", line.strip())
        if m:
            hashes[m.group(2)] = m.group(1)
    return hashes


def verified_protos():
    hashes = provenance_hashes()
    protos = sorted(p.relative_to(PROTO_ROOT).as_posix() for p in (PROTO_ROOT / "meshtastic").glob("*.proto"))
    listed = sorted(k for k in hashes if k.endswith(".proto"))
    if protos != listed:
        fail(f"vendored .proto files {protos} do not match PROVENANCE {listed}")
    for rel, want in hashes.items():
        got = hashlib.sha256((PROTO_ROOT / rel).read_bytes()).hexdigest()
        if got != want:
            fail(f"{rel}: sha256 {got} does not match PROVENANCE {want}")
    return protos


def generate(protoc, plugin, protos, out_dir):
    args = [
        protoc,
        "--proto_path=" + str(PROTO_ROOT),
        "--plugin=protoc-gen-go=" + plugin,
        "--go_out=" + str(out_dir),
        "--go_opt=module=" + MODULE,
    ]
    args += [f"--go_opt=M{p}={GO_PACKAGE};meshpb" for p in protos]
    args += protos
    r = subprocess.run(args, capture_output=True, text=True, check=False)
    if r.returncode != 0:
        fail("protoc failed:\n" + r.stderr)
    produced = out_dir / OUT_REL
    files = sorted(produced.glob("*.pb.go"))
    if len(files) != len(protos):
        fail(f"expected {len(protos)} generated files, got {[f.name for f in files]}")
    return {f.name: f.read_bytes() for f in files}


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--protoc", default=os.environ.get("PROTOC", "protoc"))
    ap.add_argument("--protoc-gen-go", dest="plugin", default=os.environ.get("PROTOC_GEN_GO", "protoc-gen-go"))
    ap.add_argument("--check", action="store_true", help="compare with checked-in files; do not write")
    a = ap.parse_args()

    protoc, plugin = shutil.which(a.protoc), shutil.which(a.plugin)
    if not protoc or not plugin:
        fail("protoc and protoc-gen-go are required (see docs/MESHTASTIC-PROTOBUFS.md)")
    pv, gv, want_gv = tool_version(protoc), tool_version(plugin), gomod_protobuf_version()
    if pv != PROTOC_VERSION:
        fail(f"protoc reports {pv!r}; expected {PROTOC_VERSION!r}")
    if gv.split()[-1] != want_gv:
        fail(f"protoc-gen-go reports {gv!r}; go.mod pins {PROTOBUF_GO_MODULE} {want_gv}")
    protos = verified_protos()
    print(f"protoc: {pv}\nprotoc-gen-go: {gv}\nprotos: {len(protos)} verified against PROVENANCE")

    with tempfile.TemporaryDirectory() as tmp:
        generated = generate(protoc, plugin, protos, pathlib.Path(tmp))
    dest = ROOT / OUT_REL
    existing = {f.name: f.read_bytes() for f in dest.glob("*.pb.go")} if dest.is_dir() else {}
    if a.check:
        diff = sorted(set(generated) ^ set(existing)) + sorted(n for n in generated if n in existing and generated[n] != existing[n])
        if diff:
            print("out of date: " + ", ".join(diff), file=sys.stderr)
            return 1
        print(f"up to date: {len(generated)} files in {OUT_REL}")
        for name in sorted(generated):
            print(f"{hashlib.sha256(generated[name]).hexdigest()}  {OUT_REL}/{name}")
        return 0
    dest.mkdir(parents=True, exist_ok=True)
    for name in set(existing) - set(generated):
        (dest / name).unlink()
    for name, data in sorted(generated.items()):
        (dest / name).write_bytes(data)
        print(f"{hashlib.sha256(data).hexdigest()}  {OUT_REL}/{name}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
