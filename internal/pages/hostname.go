package pages

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/idna"
)

// browserHostnames is the UTS #46 processing browsers apply to a hostname
// before they look it up (the WHATWG URL Standard's "domain to ASCII"):
// non-transitional mapping, so ß and ς stay what they are; case and width
// folding, so İstanbul.com is xn--istanbul-o0e.com and ｗｗｗ.example.com
// is www.example.com; the Bidi and ContextJ rules; no hyphen check, because
// labels such as r3---sn-abc are in common use; and, as browsers, no STD3
// rule, so an ASCII character a hostname cannot carry (an underscore, a
// wildcard, an IP address's brackets) reaches the platform, which says why
// it refuses it. A label already in its xn-- form must decode to a valid
// label, which refuses xn--bü.example instead of prefixing it a second time.
var browserHostnames = idna.New(
	idna.MapForLookup(),
	idna.StrictDomainName(false),
	idna.Transitional(false),
	idna.BidiRule(),
	idna.CheckHyphens(false),
)

// ASCIIHostname answers a custom domain hostname as the platform takes it
// and as a browser would look it up: mapped the UTS #46 way (lowercased,
// width folded, the ideographic full stops read as dots), without a
// trailing dot, and with every label that is not ASCII written in its xn--
// form. A name UTS #46 refuses (an xn-- label that does not decode, a code
// point no domain name may hold) is refused with why. What else makes a
// valid custom domain (letters, digits and hyphens, label lengths, not a
// wildcard, an IP address or a public suffix) is the platform's to say: it
// refuses such a name with a sentence that says why.
func ASCIIHostname(hostname string) (string, error) {
	if !utf8.ValidString(hostname) {
		return "", errors.New("the hostname is not valid UTF-8")
	}
	trimmed := strings.TrimSpace(hostname)
	converted, convertError := browserHostnames.ToASCII(trimmed)
	if convertError != nil {
		return "", fmt.Errorf("the hostname %q is not a domain name a browser can look up: %w", trimmed, convertError)
	}
	return strings.TrimSuffix(converted, "."), nil
}

// ClaimedHostname answers the hostname of a domain the site already claims,
// for verify and remove. A plain-ASCII name is passed through lowercased,
// without the UTS #46 check: a domain claimed by an earlier CLI, which wrote
// ｗｗｗ.example.com as xn--8i7caa.example.com, must still be verifiable and
// removable under the name the platform holds. Any other name is mapped as
// ASCIIHostname maps it.
func ClaimedHostname(hostname string) (string, error) {
	trimmed := strings.TrimSpace(hostname)
	if isASCII(trimmed) {
		return strings.TrimSuffix(strings.ToLower(trimmed), "."), nil
	}
	return ASCIIHostname(hostname)
}

func isASCII(text string) bool {
	for index := 0; index < len(text); index++ {
		if text[index] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}
