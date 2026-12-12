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
		// ASCII a hostname cannot carry is passed on for the platform to
		// refuse with its own sentence (a wildcard, an IP address).
		{"_dmarc.Example.com", "_dmarc.example.com"},
		{"*.example.com", "*.example.com"},
		{"[::1]", "[::1]"},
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

func TestClaimedHostnamePassesAPlainASCIINameThroughForVerifyAndRemove(t *testing.T) {
	for _, testCase := range []struct {
		hostname string
		want     string
	}{
		// What the earlier encoder claimed for ｗｗｗ.example.com: its
		// xn-- label decodes to fullwidth letters UTS #46 maps away, so
		// ASCIIHostname refuses it, but the platform holds it by this name.
		{"xn--8i7caa.example.com", "xn--8i7caa.example.com"},
		{"  WWW.Example.COM. ", "www.example.com"},
		{"bücher.example", "xn--bcher-kva.example"},
		{"ｗｗｗ.example.com", "www.example.com"},
	} {
		got, convertError := ClaimedHostname(testCase.hostname)
		if convertError != nil || got != testCase.want {
			t.Errorf("ClaimedHostname(%q) = %q, %v; want %q", testCase.hostname, got, convertError, testCase.want)
		}
	}
	if _, convertError := ASCIIHostname("xn--8i7caa.example.com"); convertError == nil {
		t.Error("ASCIIHostname accepted xn--8i7caa.example.com, so this test no longer covers the old claims")
	}
	if _, convertError := ClaimedHostname("xn--bü.example"); convertError == nil {
		t.Error("ClaimedHostname accepted a non-ASCII label already in its xn-- form")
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
