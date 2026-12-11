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
// is www.example.com; the Bidi and ContextJ rules; and no hyphen check,
// because labels such as r3---sn-abc are in common use. It also keeps
// STD3's letters, digits and hyphens, the only ASCII a custom domain can
// carry, so an underscore or a space is refused here rather than by the
// platform. A label already in its xn-- form must decode to a valid label,
// which refuses xn--bü.example instead of prefixing it a second time.
var browserHostnames = idna.New(
	idna.MapForLookup(),
	idna.Transitional(false),
	idna.BidiRule(),
	idna.CheckHyphens(false),
)

// ASCIIHostname answers a custom domain hostname as the platform takes it
// and as a browser would look it up: mapped the UTS #46 way (lowercased,
// width folded, the ideographic full stops read as dots), without a
// trailing dot, and with every label that is not ASCII written in its xn--
// form. A name a browser would not look up is refused with why. What else
// makes a valid custom domain (label lengths, not a public suffix) is the
// platform's to say: it refuses such a name with a sentence that says why.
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
