package pages

import (
	"strings"
	"testing"
)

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
		{"例え。中国。", "xn--r8jz45g.xn--fiqs8s"},
		// RFC 3492 section 7.1, sample (L): basic code points before the
		// delimiter, mixed case folded first.
		{"3年b組金八先生.example", "xn--3b-ww4c5e180e575a65lsy2b.example"},
		{"xn--bcher-kva.example", "xn--bcher-kva.example"},
		{"XN--BCHER-KVA.example", "xn--bcher-kva.example"},
		// UTS #46 maps U+0130 to i followed by U+0307 COMBINING DOT
		// ABOVE, as browsers do; Go's simple lowercasing gave the plain i
		// of a different registrable domain, istanbul.com.
		{"İstanbul.com", "xn--istanbul-o0e.com"},
		// Fullwidth letters and the fullwidth full stop fold to ASCII.
		{"ｗｗｗ.example.com", "www.example.com"},
		{"ｗｗｗ．ｅｘａｍｐｌｅ．ｃｏｍ", "www.example.com"},
		// Non-transitional processing, as browsers have used since 2023:
		// ß stays ß rather than becoming ss.
		{"faß.de", "xn--fa-hia.de"},
		// Hyphens in the third and fourth position are in common use and
		// browsers accept them.
		{"r3---sn-abc.example.com", "r3---sn-abc.example.com"},
	} {
		got, convertError := ASCIIHostname(testCase.hostname)
		if convertError != nil || got != testCase.want {
			t.Errorf("ASCIIHostname(%q) = %q, %v; want %q", testCase.hostname, got, convertError, testCase.want)
		}
	}
}

func TestASCIIHostnameRefusesNamesABrowserWouldNotLookUp(t *testing.T) {
	for _, hostname := range []string{
		// A label already in its xn-- form that is not ASCII: it used to
		// be prefixed a second time, as xn--xn--b-.
		"xn--bü.example",
		// An xn-- label that does not decode, and one that decodes to
		// plain ASCII.
		"xn--a.example",
		"xn--abc-.example",
		"www.exa_mple.com",
		"www.exa mple.com",
	} {
		got, convertError := ASCIIHostname(hostname)
		if convertError == nil {
			t.Errorf("ASCIIHostname(%q) = %q, want a refusal", hostname, got)
			continue
		}
		if !strings.Contains(convertError.Error(), "is not a domain name a browser can look up") {
			t.Errorf("ASCIIHostname(%q) refused with %q, which does not say why", hostname, convertError)
		}
	}
}

func TestASCIIHostnameAnswersAnEmptyNameEmpty(t *testing.T) {
	for _, hostname := range []string{"", "   ", "."} {
		if got, convertError := ASCIIHostname(hostname); convertError != nil || got != "" {
			t.Errorf("ASCIIHostname(%q) = %q, %v; want empty", hostname, got, convertError)
		}
	}
}

func TestASCIIHostnameRefusesInvalidUTF8(t *testing.T) {
	if _, convertError := ASCIIHostname("b\xffcher.example"); convertError == nil {
		t.Fatal("invalid UTF-8 was accepted")
	}
}
