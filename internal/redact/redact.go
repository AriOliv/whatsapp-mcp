// Package redact masks payment and login secrets in text before it leaves the
// server for an AI model. It works on text only (never on images or files) and
// on patterns, so it lowers the risk of a leak rather than ruling one out.
// When unsure it hides: a masked amount costs less than an exposed card.
package redact

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
)

const (
	Card    = "[card number hidden]"
	Account = "[account number hidden]"
	ID      = "[ID number hidden]"
	Secret  = "[hidden]"
)

var (
	urlRe = regexp.MustCompile(`https?://\S+`)
	// Digits, optionally spaced, dashed, dotted or wrapped onto a new line.
	digitSpanRe = regexp.MustCompile(`\d(?:[ \t\n\r.\x{00a0}\x{2010}-\x{2014}-]{0,3}\d)+`)
	groupedRe   = regexp.MustCompile(`\b\d{4}([ .-])\d{4}[ .-]\d{4}[ .-]\d{4}\b`)
	aadhaarRe   = regexp.MustCompile(`\b[2-9]\d{3}[ -]\d{4}[ -]\d{4}\b`)
	aadhaarKwRe = regexp.MustCompile(`(?i)(\ba+dh?aa?r\b[^\d\n]{0,20})\d{4}[ -]?\d{4}[ -]?\d{4}\b`)
	panRe       = regexp.MustCompile(`(?i)\b[A-Z]{3}[ABCFGHJLPT][A-Z]\d{4}[A-Z]\b`)
	accountRe   = regexp.MustCompile(`(?i)((?:whatsapp )?\b(?:a/c|acc?t|account)\b[^\d\n]{0,20})\d[\d -]{7,20}\d\b`)

	cvvRe    = regexp.MustCompile(`(?i)\b(?:cvv2?|cvc2?|security code)\b`)
	shortRe  = regexp.MustCompile(`\b\d{3,4}\b`)
	expiryRe = regexp.MustCompile(`\b(?:0?[1-9]|1[0-2]) ?[/-] ?(?:20)?\d{2}\b`)

	otpRe     = regexp.MustCompile(`(?i)\b(?:otp|one[- ]time (?:password|passcode|code|pin)|(?:verification|login|security|confirmation|authentication) code|passcode)\b`)
	otpCodeRe = regexp.MustCompile(`\b(?:\d{4,8}|\d{3}[ -]\d{3})\b`)
	pinRe     = regexp.MustCompile(`(?i)(\b(?:m?pin|pin (?:no|number))\b[^\w\n]{0,4}(?:(?:is|hai)\b[^\w\n]{0,3})?)\d{4,6}\b`)

	passwordRe = regexp.MustCompile(`(?i)(\b(?:password|passwd|pwd|passphrase|senha)\b\s*(?:[:=]|-\s|\bis\b\s*:?)\s*)([^\s\[]\S{2,})`)
	tokenRe    = regexp.MustCompile(`\b(?:sk-[A-Za-z0-9_-]{16,}|gh[pousr]_[A-Za-z0-9]{20,}|github_pat_\w{20,}|AKIA[A-Z0-9]{16}|xox[abprs]-[A-Za-z0-9-]{10,}|AIza[\w-]{35})`)
	keyBlockRe = regexp.MustCompile(`(?s)-----BEGIN [A-Z ]*PRIVATE KEY-----.*?(?:-----END [A-Z ]*PRIVATE KEY-----|$)`)

	// A whole message that is only a CVV, PIN, code or expiry date.
	loneCodeRe = regexp.MustCompile(`^\s*(?:\d{3,8}|(?:0?[1-9]|1[0-2]) ?[/-] ?(?:20)?\d{2})\s*$`)
)

// Text masks secrets in s.
func Text(s string) string {
	out, _ := mask(s)
	return out
}

// Messages masks the bodies of neighbouring messages in one chat. People often
// send a card number and its CVV separately, so a message that is nothing but
// a short code is hidden when a nearby one holds or asks for a secret.
func Messages(bodies []string) []string {
	const reach = 4
	out := make([]string, len(bodies))
	hot := make([]bool, len(bodies))
	for i, b := range bodies {
		out[i], hot[i] = mask(b)
	}
	for i, b := range bodies {
		if !loneCodeRe.MatchString(b) {
			continue
		}
		for j := max(0, i-reach); j <= min(len(bodies)-1, i+reach); j++ {
			if hot[j] {
				out[i] = Secret
				break
			}
		}
	}
	return out
}

// mask also reports whether s is about a card or a one-time code.
func mask(s string) (string, bool) {
	if s == "" {
		return s, false
	}
	hot := cvvRe.MatchString(s) || otpRe.MatchString(s)
	s = keyBlockRe.ReplaceAllString(s, Secret)
	s = tokenRe.ReplaceAllString(s, Secret)
	s = passwordRe.ReplaceAllString(s, "${1}"+Secret)

	card := strings.Contains(s, Card)
	s = outsideURLs(s, func(t string) string {
		masked := maskCards(t)
		card = card || masked != t
		return masked
	})
	isCard := card || cvvRe.MatchString(s)
	isOTP := otpRe.MatchString(s)
	s = outsideURLs(s, func(t string) string {
		t = aadhaarKwRe.ReplaceAllString(t, "${1}"+ID)
		t = aadhaarRe.ReplaceAllStringFunc(t, func(m string) string {
			if verhoeff(digits(m)) {
				return ID
			}
			return m
		})
		t = panRe.ReplaceAllString(t, ID)
		t = accountRe.ReplaceAllStringFunc(t, func(m string) string {
			if strings.HasPrefix(strings.ToLower(m), "whatsapp ") {
				return m // a phone number, not a bank account
			}
			return accountRe.ReplaceAllString(m, "${1}"+Account)
		})
		t = pinRe.ReplaceAllString(t, "${1}"+Secret)
		if isCard {
			t = expiryRe.ReplaceAllString(t, Secret)
			t = shortRe.ReplaceAllString(t, Secret)
		}
		if isOTP {
			t = otpCodeRe.ReplaceAllString(t, Secret)
		}
		return t
	})
	return s, hot || card
}

// outsideURLs applies f to everything but links, whose long ids look like cards.
func outsideURLs(s string, f func(string) string) string {
	var b strings.Builder
	last := 0
	for _, u := range urlRe.FindAllStringIndex(s, -1) {
		b.WriteString(f(s[last:u[0]]))
		b.WriteString(s[u[0]:u[1]])
		last = u[1]
	}
	b.WriteString(f(s[last:]))
	return b.String()
}

func maskCards(s string) string {
	s = groupedRe.ReplaceAllString(s, Card) // even with a mistyped digit
	return digitSpanRe.ReplaceAllStringFunc(s, func(span string) string {
		var pos []int
		for i := 0; i < len(span); i++ {
			if span[i] >= '0' && span[i] <= '9' {
				pos = append(pos, i)
			}
		}
		starts := func(i int) bool { return i == 0 || pos[i] != pos[i-1]+1 }
		ends := func(i int) bool { return i == len(pos)-1 || pos[i+1] != pos[i]+1 }
		all := digits(span)
		var b strings.Builder
		last := 0
		for i := 0; i < len(pos); i++ {
			if !starts(i) {
				continue
			}
			for n := 19; n >= 13; n-- {
				if i+n > len(pos) || !ends(i+n-1) || !isCardNumber(all[i:i+n]) {
					continue
				}
				b.WriteString(span[last:pos[i]])
				b.WriteString(Card)
				last = pos[i+n-1] + 1
				i += n - 1
				break
			}
		}
		b.WriteString(span[last:])
		return b.String()
	})
}

// isCardNumber checks the issuer prefix, the length and the Luhn checksum.
func isCardNumber(d string) bool {
	n := len(d)
	ok := false
	switch p2 := d[:2]; {
	case d[0] == '4':
		ok = n == 13 || n == 16 || n == 19
	case p2 >= "51" && p2 <= "55", d[:4] >= "2221" && d[:4] <= "2720":
		ok = n == 16
	case p2 == "34" || p2 == "37":
		ok = n == 15
	case p2 == "30" || p2 == "36" || p2 == "38" || p2 == "39":
		ok = n == 14 || n == 16
	case p2 == "35" || p2 == "50" || p2 == "56" || p2 == "58" || d[0] == '6' || p2 == "81" || p2 == "82":
		ok = n >= 16
	}
	if !ok {
		return false
	}
	sum := 0
	for i := range d {
		v := int(d[n-1-i] - '0')
		if i%2 == 1 {
			if v *= 2; v > 9 {
				v -= 9
			}
		}
		sum += v
	}
	return sum%10 == 0
}

func digits(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, s)
}

var (
	verD = [10]string{"0123456789", "1234067895", "2340178956", "3401289567", "4012395678", "5987604321", "6598710432", "7659821043", "8765932104", "9876543210"}
	verP = [8]string{"0123456789", "1576283094", "5803796142", "8916043527", "9453126870", "4286573901", "2793806415", "7046913258"}
)

// verhoeff is the checksum Aadhaar numbers carry.
func verhoeff(d string) bool {
	c := 0
	for i := range d {
		c = int(verD[c][verP[i%8][d[len(d)-1-i]-'0']-'0'] - '0')
	}
	return c == 0
}

// structural fields hold ids, addresses and file data that tools need intact.
var structural = map[string]bool{
	"jid": true, "chat_jid": true, "sender_jid": true, "id": true, "message_id": true,
	"number": true, "to": true, "kind": true, "mimetype": true, "data_base64": true,
	"picture_url": true, "invite_link": true, "redactedphone": true,
}

var secretFieldRe = regexp.MustCompile(`(?i)\b(?:cvv2?|cvc2?|otp|m?pin|password|passcode|senha)\b`)

// JSON masks every string value of a JSON document. It returns the input
// untouched when there is nothing to hide; ok is false if raw is not JSON.
func JSON(raw []byte) (out []byte, ok bool) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if dec.Decode(&v) != nil || dec.More() {
		return raw, false
	}
	changed := false
	v = walk(v, "", &changed)
	if !changed {
		return raw, true
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return []byte(`"` + Secret + `"`), true
	}
	return b, true
}

func walk(v any, key string, changed *bool) any {
	switch t := v.(type) {
	case map[string]any:
		for k, e := range t {
			t[k] = walk(e, k, changed)
		}
	case []any:
		for i, e := range t {
			t[i] = walk(e, key, changed)
		}
	case string:
		if structural[strings.ToLower(key)] {
			return t
		}
		m := Text(t)
		if t != "" && secretFieldRe.MatchString(strings.ReplaceAll(key, "_", " ")) {
			m = Secret
		}
		if m != t {
			*changed = true
		}
		return m
	}
	return v
}
