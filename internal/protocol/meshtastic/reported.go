package meshtastic

import (
	"fmt"

	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// ReportedFromRadio wraps a section payload, unchanged, in the FromRadio
// message the radio sends for it during configuration sync (config,
// moduleConfig or channel), so a client can apply a verified readback exactly
// as if the radio had reported it. The owner has no such message.
func ReportedFromRadio(section string, payload []byte) ([]byte, error) {
	s, e := lookupSection(section)
	if e != nil {
		return nil, e
	}
	name := map[sectionKind]protoreflect.Name{kindConfig: "config", kindModule: "moduleConfig", kindChannel: "channel"}[s.kind]
	if name == "" {
		return nil, fmt.Errorf("%s is not reported by FromRadio", section)
	}
	if _, _, e = s.parse(payload); e != nil {
		return nil, e
	}
	fd := fromRadioDesc.Fields().ByName(name)
	return protowire.AppendBytes(protowire.AppendTag(nil, fd.Number(), protowire.BytesType), payload), nil
}
