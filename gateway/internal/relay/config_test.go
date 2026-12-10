package relay

import "testing"

func TestParseUpstreams(t *testing.T) {
	for _, tc := range []struct {
		web  string
		args []string
		want string
	}{
		{"https://portal", nil, "https://portal"},
		{"https://portal", []string{"platform=http://local/base"}, "http://local/base"},
		{"", []string{"echo=http://echo"}, ""},
	} {
		got, err := ParseUpstreams(tc.web, tc.args)
		if err != nil || got["platform"] != tc.want {
			t.Fatalf("got %v, %v for %+v", got, err, tc)
		}
	}
	for _, args := range [][]string{{"platform="}, {"echo=http://a", "echo=http://b"}, {"bad/name=http://a"}, {"malformed"}} {
		if _, err := ParseUpstreams("http://portal", args); err == nil {
			t.Errorf("accepted %v", args)
		}
	}
	if _, err := ParseUpstreams("file:///portal", nil); err == nil {
		t.Error("accepted invalid Platform URL")
	}
}
