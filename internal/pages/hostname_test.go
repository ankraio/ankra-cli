package pages

import "testing"

func TestASCIIHostnameWritesInternationalisedLabelsInTheirXNForm(t *testing.T) {
	for _, testCase := range []struct {
		hostname string
		want     string
	}{
		{"www.example.com", "www.example.com"},
		{"  WWW.Example.COM.  ", "www.example.com"},
		{"bücher.example", "xn--bcher-kva.example"},
		{"MÜNCHEN.example", "xn--mnchen-3ya.example"},
		{"www.españa.com", "www.xn--espaa-rta.com"},
		{"例え.中国", "xn--r8jz45g.xn--fiqs8s"},
		{"bücher。example", "xn--bcher-kva.example"},
		// RFC 3492 section 7.1, sample (L): basic code points before the
		// delimiter, mixed case folded first.
		{"3年b組金八先生.example", "xn--3b-ww4c5e180e575a65lsy2b.example"},
		{"xn--bcher-kva.example", "xn--bcher-kva.example"},
	} {
		got, convertError := ASCIIHostname(testCase.hostname)
		if convertError != nil || got != testCase.want {
			t.Errorf("ASCIIHostname(%q) = %q, %v; want %q", testCase.hostname, got, convertError, testCase.want)
		}
	}
}

func TestASCIIHostnameRefusesInvalidUTF8(t *testing.T) {
	if _, convertError := ASCIIHostname("b\xffcher.example"); convertError == nil {
		t.Fatal("invalid UTF-8 was accepted")
	}
}
