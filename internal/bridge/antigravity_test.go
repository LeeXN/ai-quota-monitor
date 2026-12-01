package bridge

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestAntigravityReadingRejectsAmbiguousAndUnidentifiedData(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	zero := 0.0
	reading := AntigravityReading{Type: "antigravity", Version: 1, Profile: strings.Repeat("a", 32), Slot: "0", ObservedAt: time.Now().Unix(), Windows: []AntigravityWindow{{Group: "Claude and GPT models", Period: "weekly", Remaining: &zero}, {Group: "Claude and GPT models", Period: "five_hour", NotApplicable: true}}}
	if err := saveAntigravity(reading); err != nil {
		t.Fatal(err)
	}
	readings, err := AntigravityReadings()
	if err != nil || len(readings) != 1 || readings[0].Windows[0].Remaining == nil || *readings[0].Windows[0].Remaining != 0 || !readings[0].Windows[1].NotApplicable {
		t.Fatalf("zero or unavailable window changed: %+v, %v", readings, err)
	}
	bad := reading
	bad.Windows = append([]AntigravityWindow(nil), reading.Windows...)
	bad.Windows[1].Remaining = &zero
	if err := bad.Validate(time.Now()); err == nil {
		t.Fatal("accepted a percentage for a not-applicable window")
	}
	bad = reading
	bad.AccountEmail = "different@example.test"
	if err := bad.Validate(time.Now()); err == nil {
		t.Fatal("accepted an account email without its verified hash")
	}
	data, _ := json.Marshal(reading)
	data = bytes.Replace(data, []byte(`"version":1`), []byte(`"cookie":"must-not-be-saved","version":1`), 1)
	var in, out bytes.Buffer
	_ = binary.Write(&in, binary.LittleEndian, uint32(len(data)))
	_, _ = in.Write(data)
	if err := ServeNative(&in, &out); err != nil {
		t.Fatal(err)
	}
	readings, err = AntigravityReadings()
	if err != nil || len(readings) != 1 {
		t.Fatalf("reading missing: %v", err)
	}
	encoded, _ := json.Marshal(readings)
	if bytes.Contains(encoded, []byte("must-not-be-saved")) {
		t.Fatal("browser credential was retained")
	}
}
