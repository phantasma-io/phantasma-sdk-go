package carbon

import "testing"

// RegisterName arguments are the 32-byte address followed by the name as a SmallString; the
// planner reads the name length out of them.
func TestRegisterNameArgsRoundTrip(t *testing.T) {
	args := RegisterNameArgs{Address: repeatedBytes32(0x11), Name: MustSmallString("alice")}
	encoded := Serialize(&args)
	want := "1111111111111111111111111111111111111111111111111111111111111111" + "05" + "616C696365"
	if hexString(encoded) != want {
		t.Fatalf("encoded = %s, want %s", hexString(encoded), want)
	}
	var decoded RegisterNameArgs
	if _, err := Deserialize(encoded, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded != args {
		t.Fatalf("decoded = %+v, want %+v", decoded, args)
	}
	if GovernanceMethodRegisterName != 1 || GovernanceMethodSetGasConfig != 3 {
		t.Fatalf("governance method ids changed")
	}
}
