package meshcore

// Telemetry replies are Cayenne LPP produced by electroniccats/CayenneLPP 1.6.1
// (platformio.ini:26 at the pin; library commit 8ac5a60863c396fd412e68a64f7f935b7422ddd7):
// records of [channel, type, value bytes MSB first] (CayenneLPP.cpp:593-641),
// sizes, multipliers and signedness from CayenneLPP.h:27-111 and
// CayenneLPP.cpp:556-588. Variable-length polylines and unknown types stop
// decoding; the remaining byte count is reported instead of guessed.

type TelemetryRecord struct {
	Channel byte      `json:"channel"`
	Type    byte      `json:"type"`
	Name    string    `json:"name"`
	Values  []float64 `json:"values"`
}
type Telemetry struct {
	Records   []TelemetryRecord `json:"records"`
	Undecoded int               `json:"undecoded"`
}

type lppType struct {
	name   string
	width  int     // bytes per value
	count  int     // values per record
	mult   float64 // divisor
	signed bool
}

var lppTypes = map[byte]lppType{
	0:   {"digitalInput", 1, 1, 1, false},
	1:   {"digitalOutput", 1, 1, 1, false},
	2:   {"analogInput", 2, 1, 100, true},
	3:   {"analogOutput", 2, 1, 100, true},
	100: {"genericSensor", 4, 1, 1, false},
	101: {"luminosity", 2, 1, 1, false},
	102: {"presence", 1, 1, 1, false},
	103: {"temperature", 2, 1, 10, true},
	104: {"relativeHumidity", 1, 1, 2, false},
	113: {"accelerometer", 2, 3, 1000, true},
	115: {"barometricPressure", 2, 1, 10, false},
	116: {"voltage", 2, 1, 100, true},
	117: {"current", 2, 1, 1000, true},
	118: {"frequency", 4, 1, 1, false},
	120: {"percentage", 1, 1, 1, false},
	121: {"altitude", 2, 1, 1, true},
	125: {"concentration", 2, 1, 1, false},
	128: {"power", 2, 1, 1, false},
	130: {"distance", 4, 1, 1000, false},
	131: {"energy", 4, 1, 1000, false},
	132: {"direction", 2, 1, 1, false},
	133: {"unixTime", 4, 1, 1, false},
	134: {"gyrometer", 2, 3, 100, true},
	135: {"colour", 1, 3, 1, false},
	136: {"gps", 3, 3, 10000, true}, // latitude/longitude /10000, altitude /100 (CayenneLPP.cpp:847-869)
	142: {"switch", 1, 1, 1, false},
}

func lppValue(b []byte, signed bool) float64 {
	var v uint32
	for _, x := range b {
		v = v<<8 | uint32(x)
	}
	if signed && b[0]&0x80 != 0 {
		return float64(int64(v) - int64(1)<<(8*len(b)))
	}
	return float64(v)
}

func decodeTelemetry(p []byte) Telemetry {
	out := Telemetry{Records: []TelemetryRecord{}}
	for i := 0; i < len(p); {
		if i+2 > len(p) {
			out.Undecoded = len(p) - i
			break
		}
		t, ok := lppTypes[p[i+1]]
		size := t.width * t.count
		if !ok || i+2+size > len(p) {
			out.Undecoded = len(p) - i
			break
		}
		r := TelemetryRecord{Channel: p[i], Type: p[i+1], Name: t.name, Values: make([]float64, t.count)}
		for j := 0; j < t.count; j++ {
			v := lppValue(p[i+2+j*t.width:i+2+(j+1)*t.width], t.signed)
			div := t.mult
			if r.Type == 136 && j == 2 {
				div = 100
			}
			r.Values[j] = v / div
		}
		out.Records = append(out.Records, r)
		i += 2 + size
	}
	return out
}
