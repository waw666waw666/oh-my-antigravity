package upstream

import (
	"encoding/binary"
	"testing"
	"unicode/utf16"
)

func encodeUTF16(s string, order binary.ByteOrder, withBOM bool) []byte {
	u16s := utf16.Encode([]rune(s))
	var out []byte
	if withBOM {
		if order == binary.LittleEndian {
			out = append(out, 0xFF, 0xFE)
		} else {
			out = append(out, 0xFE, 0xFF)
		}
	}
	buf := make([]byte, 2)
	for _, u := range u16s {
		order.PutUint16(buf, u)
		out = append(out, buf...)
	}
	return out
}

func TestParseWSLMirroredConfig(t *testing.T) {
	cases := []struct {
		name string
		raw  []byte
		want bool
	}{
		{
			name: "mirrored exact",
			raw:  []byte("[wsl2]\nnetworkingMode=mirrored\n"),
			want: true,
		},
		{
			name: "utf8 bom from notepad",
			raw:  append([]byte{0xEF, 0xBB, 0xBF}, []byte("[wsl2]\r\nnetworkingMode=mirrored\r\n")...),
			want: true,
		},
		{
			name: "utf16le bom from powershell 5.1",
			raw:  encodeUTF16("[wsl2]\r\nnetworkingMode=mirrored\r\n", binary.LittleEndian, true),
			want: true,
		},
		{
			name: "utf16be bom",
			raw:  encodeUTF16("[wsl2]\nnetworkingMode=mirrored\n", binary.BigEndian, true),
			want: true,
		},
		{
			name: "utf16le without bom",
			raw:  encodeUTF16("[wsl2]\nnetworkingMode=mirrored\n", binary.LittleEndian, false),
			want: true,
		},
		{
			name: "mirrored case and spaces and comments",
			raw:  []byte("; header\n[WSL2]\nmemory=8GB # cap\n  NetworkingMode = Mirrored ; enable\n"),
			want: true,
		},
		{
			name: "last assignment overrides earlier mirrored",
			raw:  []byte("[wsl2]\nnetworkingMode=mirrored\nnetworkingMode=nat\n"),
			want: false,
		},
		{
			name: "wrong section",
			raw:  []byte("[experimental]\nnetworkingMode=mirrored\n[wsl2]\nprocessors=4\n"),
			want: false,
		},
		{
			name: "empty",
			raw:  nil,
			want: false,
		},
	}

	for _, tc := range cases {
		if got := ParseWSLMirroredConfig(DecodeConfigText(tc.raw)); got != tc.want {
			t.Fatalf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestParseProcNetRouteGateway(t *testing.T) {
	sample := "Iface\tDestination\tGateway \tFlags\tRefCnt\tUse\tMetric\tMask\t\tMTU\tWindow\tIRTT\n" +
		"eth0\t00000000\t013016AC\t0003\t0\t0\t0\t00000000\t0\t0\t0\n" +
		"eth0\t003016AC\t00000000\t0001\t0\t0\t0\t00F0FFFF\t0\t0\t0\n"
	if got := ParseProcNetRouteGateway(sample); got != "172.22.48.1" {
		t.Fatalf("expected 172.22.48.1, got %q", got)
	}

	sample2 := "Iface\tDestination\tGateway\tFlags\n" +
		"eth0\t00000000\t010010AC\t0003\n"
	if got := ParseProcNetRouteGateway(sample2); got != "172.16.0.1" {
		t.Fatalf("expected 172.16.0.1, got %q", got)
	}

	if got := ParseProcNetRouteGateway("Iface\tDestination\tGateway\nlo\t00000000\t0100007F\n"); got != "" {
		t.Fatalf("expected loopback gateway ignored, got %q", got)
	}
}
