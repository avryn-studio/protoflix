package identity

import (
	"net/mail"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"protoflix/server/internal/platform/id"
)

var (
	colorRe     = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	localeRe    = regexp.MustCompile(`^[a-z]{2,3}(-[A-Za-z0-9]{2,8})*$`)
	quickCodeRe = regexp.MustCompile(`^[0-9]{4}$`)
)

// normalizeEmail returns the lookup form of an address: trimmed and
// lowercased (domain and local part; providers that distinguish case in the
// local part are vanishingly rare, and two accounts differing only by case
// would be a trap).
func normalizeEmail(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > 254 {
		return "", false
	}
	addr, err := mail.ParseAddress(s)
	if err != nil || addr.Address != s || addr.Name != "" {
		return "", false
	}
	return strings.ToLower(s), true
}

func normalizeEmailMust(s string) string {
	n, _ := normalizeEmail(s)
	return n
}

func cleanName(s string) string { return strings.TrimSpace(s) }

func checkDisplayName(v validation, s string) {
	n := utf8.RuneCountInString(s)
	if n < 1 || n > 64 {
		v.add("display_name", "1 to 64 characters")
		return
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			v.add("display_name", "control characters are not allowed")
			return
		}
	}
}

func checkColor(v validation, s string) {
	if !colorRe.MatchString(s) {
		v.add("color", "expected #RRGGBB")
	}
}

func checkLocale(v validation, s string) {
	if len(s) > 16 || !localeRe.MatchString(s) {
		v.add("locale", "expected a language tag such as fr or en")
	}
}

// checkPassword follows NIST SP 800-63B: a minimum length and no
// composition rules, but common passwords refused. 8 characters is the
// product's minimum (NIST's floor),
// a choice of the project owner for ease of use; brute force is held back
// by Argon2id and the login throttle, not by length alone.
func checkPassword(v validation, field, pw, email string) {
	n := utf8.RuneCountInString(pw)
	switch {
	case n < 8:
		v.add(field, "8 characters at least")
	case n > 256 || len(pw) > 1024:
		v.add(field, "256 characters at most")
	case strings.EqualFold(pw, email):
		v.add(field, "must differ from the email")
	case tooCommon(pw, email):
		v.add(field, "too common or too easy to guess")
	}
}

// commonPasswords are the most used passwords of 8 characters or more
// (public breach statistics, French and English), lowercased. The list
// is local: no external call.
var commonPasswords = map[string]bool{
	"password": true, "password1": true, "password123": true, "passw0rd": true, "motdepasse": true, "motdepasse1": true,
	"azertyuiop": true, "azertyui": true, "qwertyuiop": true, "qwertyui": true, "qwerty123": true, "azerty123": true,
	"iloveyou": true, "jetaime1": true, "doudou123": true, "soleil123": true, "loulou123": true, "chocolat": true,
	"football": true, "baseball": true, "sunshine": true, "princess": true, "superman": true, "starwars": true,
	"trustno1": true, "whatever": true, "letmein1": true, "welcome1": true, "bienvenue": true, "admin123": true,
	"administrator": true, "protoflix": true, "netflix1": true, "abcd1234": true, "1q2w3e4r": true, "1qaz2wsx": true,
	"zaq12wsx": true, "qwertyuiop123": true, "marseille": true, "olympique": true, "dragon123": true, "monkey123": true,
}

// tooCommon refuses listed passwords, a single repeated character,
// keyboard or digit runs, and the e-mail's local part.
func tooCommon(pw, email string) bool {
	l := strings.ToLower(pw)
	if commonPasswords[l] {
		return true
	}
	if local, _, ok := strings.Cut(strings.ToLower(email), "@"); ok && len(local) >= 4 && strings.Contains(l, local) && len(l)-len(local) < 4 {
		return true
	}
	runes := []rune(l)
	same, up, down := true, true, true
	for i := 1; i < len(runes); i++ {
		same = same && runes[i] == runes[0]
		up = up && runes[i] == runes[i-1]+1
		down = down && runes[i] == runes[i-1]-1
	}
	if same || up || down {
		return true
	}
	for _, row := range []string{"azertyuiop", "qwertyuiop", "qwertzuiop", "1234567890", "0987654321", "qsdfghjklm", "asdfghjkl"} {
		if strings.Contains(row+row, l) {
			return true
		}
	}
	return false
}

func validQuickCode(s string) bool { return quickCodeRe.MatchString(s) }

func validateDevice(d *DeviceInfo) error {
	v := validation{}
	d.Name = strings.TrimSpace(d.Name)
	d.Client = strings.TrimSpace(d.Client)
	if d.Name == "" {
		d.Name = "Appareil"
	}
	if utf8.RuneCountInString(d.Name) > 64 {
		v.add("device.name", "64 characters at most")
	}
	if d.Client == "" || len(d.Client) > 64 {
		v.add("device.client", "1 to 64 characters")
	}
	if len(d.ClientVersion) > 32 {
		v.add("device.client_version", "32 characters at most")
	}
	return v.err()
}

// validateNewAccount checks the input of setup and invitation acceptance
// and returns the account to create (ID assigned, role unset).
func (s *Service) validateNewAccount(in NewAccount, dev *DeviceInfo) (Account, error) {
	v := validation{}
	email := strings.TrimSpace(in.Email)
	if _, ok := normalizeEmail(email); !ok {
		v.add("email", "invalid address")
	}
	checkPassword(v, "password", in.Password, email)
	name := cleanName(in.DisplayName)
	checkDisplayName(v, name)
	color := in.Color
	if color == "" {
		color = "#e50914"
	}
	checkColor(v, color)
	locale := in.Locale
	if locale == "" {
		locale = "fr"
	}
	checkLocale(v, locale)
	if err := validateDevice(dev); err != nil {
		for k, m := range err.(*Error).Fields {
			v.add(k, m)
		}
	}
	if err := v.err(); err != nil {
		return Account{}, err
	}
	return Account{ID: id.New(), Email: email, DisplayName: name, Color: color, Locale: locale, State: StateActive}, nil
}
