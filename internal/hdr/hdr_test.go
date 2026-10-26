package hdr

import "testing"

// Реальный вывод ffprobe 5.1 (-show_entries stream=color_transfer:stream_side_data=dv_profile).
func TestParseProbe(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want Info
	}{
		{"dv5 без базового слоя", `{ "programs": [ ], "streams": [ { "side_data_list": [ { "dv_profile": 5 } ] } ]}`,
			Info{Kind: DolbyVision, Base: SDR, DVProfile: 5}},
		{"dv8.1 с базой HDR10", `{ "programs": [ ], "streams": [ { "color_transfer": "smpte2084", "side_data_list": [ { "dv_profile": 8 } ] } ]}`,
			Info{Kind: DolbyVision, Base: PQ, DVProfile: 8}},
		{"hdr10", `{ "programs": [ ], "streams": [ { "color_transfer": "smpte2084" } ]}`,
			Info{Kind: PQ, Base: PQ}},
		{"hlg", `{ "streams": [ { "color_transfer": "arib-std-b67" } ]}`,
			Info{Kind: HLG, Base: HLG}},
		{"sdr", `{ "streams": [ { "color_transfer": "bt709" } ]}`, Info{}},
		{"нет видео", `{ "streams": [ ]}`, Info{}},
		{"мусор", `not json`, Info{}},
	}
	for _, c := range cases {
		if got := parseProbe([]byte(c.in)); got != c.want {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestToSDRSkipsSDR(t *testing.T) {
	if args, vf := ToSDR(Info{}); args != nil || vf != "" {
		t.Fatalf("SDR не должен получать фильтр: %v %q", args, vf)
	}
}

func TestChain(t *testing.T) {
	if got := Chain("fps=1", "", "scale=160:90", "", "tile=10x10"); got != "fps=1,scale=160:90,tile=10x10" {
		t.Fatalf("got %q", got)
	}
	if got := Chain("", ""); got != "" {
		t.Fatalf("got %q", got)
	}
}

func TestKindName(t *testing.T) {
	for k, want := range map[Kind]string{SDR: "sdr", PQ: "hdr10", HLG: "hlg", DolbyVision: "dv"} {
		if got := k.Name(); got != want {
			t.Errorf("%v: got %q, want %q", k, got, want)
		}
	}
}
