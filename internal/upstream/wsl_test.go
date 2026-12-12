package upstream

import "testing"

func TestParseWSLMirroredConfig(t *testing.T) {
	cases := []struct {
		name string
		ini  string
		want bool
	}{
		{
			name: "mirrored exact",
			ini:  "[wsl2]\nnetworkingMode=mirrored\n",
			want: true,
		},
		{
			name: "mirrored case and spaces and comments",
			ini:  "; header\n[WSL2]\nmemory=8GB # cap\n  NetworkingMode = Mirrored ; enable\n",
			want: true,
		},
		{
			name: "nat mode",
			ini:  "[wsl2]\nnetworkingMode=nat\n",
			want: false,
		},
		{
			name: "wrong section",
			ini:  "[experimental]\nnetworkingMode=mirrored\n[wsl2]\nprocessors=4\n",
			want: false,
		},
		{
			name: "empty",
			ini:  "",
			want: false,
		},
	}

	for _, tc := range cases {
		if got := ParseWSLMirroredConfig(tc.ini); got != tc.want {
			t.Fatalf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}
