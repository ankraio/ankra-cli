package pages

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// ASCIIHostname answers a custom domain hostname as the platform takes it:
// lowercased, without a trailing dot, and with every label that is not ASCII
// written in its xn-- form (RFC 3492 punycode, the IDNA ACE prefix). The
// ideographic full stops IDNA treats as dots separate labels too. What else
// makes a valid hostname (label lengths, letters, digits and hyphens, not a
// public suffix) is the platform's to say: it refuses such a name with a
// sentence that says why.
//
// The module carries no IDNA library, so this is the RFC 3492 encoder
// itself with Unicode lowercasing as the only mapping; it does not apply
// NFC normalisation or the IDNA2008 tables of disallowed code points.
func ASCIIHostname(hostname string) (string, error) {
	if !utf8.ValidString(hostname) {
		return "", errors.New("the hostname is not valid UTF-8")
	}
	normalised := strings.ToLower(strings.TrimSpace(hostname))
	for _, dot := range []string{"。", "．", "｡"} {
		normalised = strings.ReplaceAll(normalised, dot, ".")
	}
	normalised = strings.TrimSuffix(normalised, ".")
	labels := strings.Split(normalised, ".")
	for index, label := range labels {
		if isASCII(label) {
			continue
		}
		encoded, encodeError := punycodeEncode(label)
		if encodeError != nil {
			return "", fmt.Errorf("the label %q of the hostname cannot be written in its xn-- form: %w", label, encodeError)
		}
		labels[index] = "xn--" + encoded
	}
	return strings.Join(labels, "."), nil
}

func isASCII(text string) bool {
	for index := 0; index < len(text); index++ {
		if text[index] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

// The RFC 3492 parameters for IDNA.
const (
	punycodeBase        = 36
	punycodeTMin        = 1
	punycodeTMax        = 26
	punycodeSkew        = 38
	punycodeDamp        = 700
	punycodeInitialBias = 72
	punycodeInitialN    = 128
	// punycodeMaxDelta keeps the arithmetic far from overflow: no label of
	// a hostname comes near it.
	punycodeMaxDelta = 1 << 30
)

var errPunycodeOverflow = errors.New("the label is too long")

// punycodeEncode is RFC 3492 section 6.3: the basic code points in order,
// a delimiter when there were any, then the rest as generalized
// variable-length integers.
func punycodeEncode(label string) (string, error) {
	runes := []rune(label)
	output := make([]byte, 0, len(label)+8)
	for _, character := range runes {
		if character < utf8.RuneSelf {
			output = append(output, byte(character))
		}
	}
	basicCount := len(output)
	handled := basicCount
	if basicCount > 0 {
		output = append(output, '-')
	}
	codePoint, delta, bias := punycodeInitialN, 0, punycodeInitialBias
	for handled < len(runes) {
		next := int(utf8.MaxRune) + 1
		for _, character := range runes {
			if int(character) >= codePoint && int(character) < next {
				next = int(character)
			}
		}
		delta += (next - codePoint) * (handled + 1)
		if delta > punycodeMaxDelta {
			return "", errPunycodeOverflow
		}
		codePoint = next
		for _, character := range runes {
			if int(character) < codePoint {
				delta++
				if delta > punycodeMaxDelta {
					return "", errPunycodeOverflow
				}
			}
			if int(character) != codePoint {
				continue
			}
			remainder := delta
			for step := punycodeBase; ; step += punycodeBase {
				threshold := punycodeThreshold(step, bias)
				if remainder < threshold {
					break
				}
				output = append(output, punycodeDigit(threshold+(remainder-threshold)%(punycodeBase-threshold)))
				remainder = (remainder - threshold) / (punycodeBase - threshold)
			}
			output = append(output, punycodeDigit(remainder))
			bias = punycodeAdapt(delta, handled+1, handled == basicCount)
			delta = 0
			handled++
		}
		delta++
		codePoint++
	}
	return string(output), nil
}

func punycodeThreshold(step int, bias int) int {
	switch {
	case step <= bias:
		return punycodeTMin
	case step >= bias+punycodeTMax:
		return punycodeTMax
	}
	return step - bias
}

func punycodeDigit(digit int) byte {
	if digit < 26 {
		return byte('a' + digit)
	}
	return byte('0' + digit - 26)
}

func punycodeAdapt(delta int, points int, isFirst bool) int {
	if isFirst {
		delta /= punycodeDamp
	} else {
		delta /= 2
	}
	delta += delta / points
	step := 0
	for delta > ((punycodeBase-punycodeTMin)*punycodeTMax)/2 {
		delta /= punycodeBase - punycodeTMin
		step += punycodeBase
	}
	return step + (punycodeBase-punycodeTMin+1)*delta/(delta+punycodeSkew)
}
