package club

import (
	"context"
	"crypto/hmac"
	"database/sql"
	"encoding/hex"
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// ProtoFlix is the follow target of ProtoFlix itself.
const ProtoFlix = "protoflix"

var moduleID = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,99}$`)

// module gives the name of something that can be followed, rated or reported,
// and whether it is a community module.
func module(ctx context.Context, q querier, id string) (name string, community bool, err error) {
	if !moduleID.MatchString(id) {
		return "", false, Refuse(404, "not_found", "Aucun module de ce nom.")
	}
	err = q.QueryRowContext(ctx, `SELECT name, community FROM catalog WHERE module = ?`, id).Scan(&name, &community)
	if err == sql.ErrNoRows {
		return "", false, Refuse(404, "not_found", "Aucun module de ce nom.")
	}
	// A community module has an id in "x." (ADR 0039), whether it came by a
	// submission or by the index.
	return name, community || strings.HasPrefix(id, "x."), err
}

// PublishModule puts a community module in the catalogue, when a submission is
// published. Its version comes with the index.
func (s *Service) PublishModule(ctx context.Context, tx *sql.Tx, id, name string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO catalog (module, name, community, updated_at) VALUES (?, ?, 1, ?)
		ON CONFLICT (module) DO UPDATE SET name = excluded.name, community = 1`, id, name, ms(s.o.Now()))
	return err
}

// AddCommunityModule puts a community module in the catalogue on its own: for the
// seed of the dev mode and for tests.
func (s *Service) AddCommunityModule(ctx context.Context, id, name string) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error { return s.PublishModule(ctx, tx, id, name) })
}

// ----- follows -----

// Follow is something an account follows.
type Follow struct {
	Target string    `json:"target"`
	Name   string    `json:"name"`
	Since  time.Time `json:"since"`
}

// Follows lists what an account follows.
func (s *Service) Follows(ctx context.Context, who *Who) ([]Follow, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT f.target, coalesce(c.name, f.target), f.created_at FROM follows f
		LEFT JOIN catalog c ON c.module = f.target WHERE f.account_id = ? ORDER BY f.created_at, f.target`, who.Account.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Follow{}
	for rows.Next() {
		var f Follow
		var at int64
		if err := rows.Scan(&f.Target, &f.Name, &at); err != nil {
			return nil, err
		}
		f.Since = fromMS(at)
		out = append(out, f)
	}
	return out, rows.Err()
}

// SetFollow follows or stops following ProtoFlix or a module.
func (s *Service) SetFollow(ctx context.Context, who *Who, target string, on bool) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		if !on {
			_, err := tx.ExecContext(ctx, `DELETE FROM follows WHERE account_id = ? AND target = ?`, who.Account.ID, target)
			return err
		}
		if _, _, err := module(ctx, tx, target); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO follows (id, account_id, target, created_at) VALUES (?, ?, ?, ?)`,
			newID("fol_"), who.Account.ID, target, ms(s.o.Now()))
		return err
	})
}

// stopToken is the link of a release mail that stops a follow, without signing
// in: the follow's id and its MAC.
func (s *Service) stopToken(followID string) string {
	return followID + "." + hex.EncodeToString(s.mac("unfollow", followID))
}

// StopByToken stops a follow from the link of a mail, and names what it was.
func (s *Service) StopByToken(ctx context.Context, token string) (*Follow, error) {
	id, sum, ok := strings.Cut(token, ".")
	got, err := hex.DecodeString(sum)
	if !ok || err != nil || len(token) > 200 || !hmac.Equal(got, s.mac("unfollow", id)) {
		return nil, errLink
	}
	var f Follow
	err = s.db.WithTx(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `SELECT f.target, coalesce(c.name, f.target) FROM follows f LEFT JOIN catalog c ON c.module = f.target WHERE f.id = ?`, id).
			Scan(&f.Target, &f.Name)
		if err == sql.ErrNoRows {
			return nil // already stopped: the same answer
		}
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM follows WHERE id = ?`, id)
		return err
	})
	return &f, err
}

// release tells the followers of a target that a version came out.
func (s *Service) release(ctx context.Context, target, name, version string) error {
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT f.id, a.email, a.name FROM follows f JOIN accounts a ON a.id = f.account_id
		WHERE f.target = ? AND a.suspended = 0 AND a.email_verified = 1`, target)
	if err != nil {
		return err
	}
	type to struct{ id, email, name string }
	var list []to
	for rows.Next() {
		var t to
		if err := rows.Scan(&t.id, &t.email, &t.name); err != nil {
			rows.Close()
			return err
		}
		list = append(list, t)
	}
	rows.Close()
	where := s.Link("/modules/" + target + "/")
	if target == ProtoFlix {
		where = s.Link("/changements/")
	}
	for _, t := range list {
		s.Mail(t.email, name+" "+version+" est sortie", fmt.Sprintf("Bonjour %s,\n\n%s %s vient de sortir.\n\n%s\n\nVous recevez ce message parce que vous suivez %s. Pour ne plus le suivre, sans vous connecter :\n\n%s\n%s",
			t.name, name, version, where, name, s.Link("/compte/?arreter="+s.stopToken(t.id)), signature))
	}
	return nil
}

// ----- ratings -----

// Rating is a public review.
type Rating struct {
	ID    string    `json:"id"`
	Name  string    `json:"name"`
	Stars int       `json:"stars"`
	Text  string    `json:"text"`
	At    time.Time `json:"at"`
}

// MyRating is the account's own review, hidden or not.
type MyRating struct {
	Stars        int       `json:"stars"`
	Text         string    `json:"text"`
	At           time.Time `json:"at"`
	Hidden       bool      `json:"hidden"`
	HiddenReason string    `json:"hidden_reason"`
}

// Ratings is GET /api/modules/{id}/ratings.
type Ratings struct {
	Module       string    `json:"module"`
	Average      *float64  `json:"average"`
	Count        int       `json:"count"`
	Distribution [5]int    `json:"distribution"`
	Items        []Rating  `json:"items"`
	Mine         *MyRating `json:"mine"`
}

// ModuleRatings gives a module's visible reviews, and the viewer's own.
func (s *Service) ModuleRatings(ctx context.Context, id string, viewer *Who) (*Ratings, error) {
	if _, _, err := module(ctx, s.db.Reader(), id); err != nil {
		return nil, err
	}
	out := &Ratings{Module: id, Items: []Rating{}}
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT r.id, a.name, r.stars, r.text, r.updated_at FROM ratings r JOIN accounts a ON a.id = r.account_id
		WHERE r.module = ? AND r.hidden = 0 AND a.suspended = 0 ORDER BY r.updated_at DESC LIMIT 500`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	sum := 0
	for rows.Next() {
		var r Rating
		var at int64
		if err := rows.Scan(&r.ID, &r.Name, &r.Stars, &r.Text, &at); err != nil {
			return nil, err
		}
		r.At = fromMS(at)
		out.Items = append(out.Items, r)
		out.Count++
		out.Distribution[r.Stars-1]++
		sum += r.Stars
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if out.Count > 0 {
		avg := math.Round(float64(sum)/float64(out.Count)*10) / 10
		out.Average = &avg
	}
	if viewer != nil {
		var m MyRating
		var at int64
		err := s.db.Reader().QueryRowContext(ctx, `SELECT stars, text, updated_at, hidden, hidden_reason FROM ratings WHERE module = ? AND account_id = ?`,
			id, viewer.Account.ID).Scan(&m.Stars, &m.Text, &at, &m.Hidden, &m.HiddenReason)
		if err == nil {
			m.At = fromMS(at)
			out.Mine = &m
		} else if err != sql.ErrNoRows {
			return nil, err
		}
	}
	return out, nil
}

func cleanText(text string, max int, required bool) (string, error) {
	text = strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))
	if !utf8.ValidString(text) || strings.IndexFunc(text, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' }) >= 0 {
		return "", Refuse(400, "text", "Ce texte contient des caractères qui ne s'affichent pas.")
	}
	if utf8.RuneCountInString(text) > max || (required && text == "") {
		return "", Refuse(400, "text", "Un texte de %d caractères au plus.", max)
	}
	return text, nil
}

// Rate gives or changes the account's review of a community module: once per
// account and module, never one's own module.
func (s *Service) Rate(ctx context.Context, who *Who, id string, stars int, text string) error {
	if stars < 1 || stars > 5 {
		return Refuse(400, "stars", "Une note de 1 à 5.")
	}
	text, err := cleanText(text, maxRatingText, false)
	if err != nil {
		return err
	}
	if !s.lim.take("rate:"+who.Account.ID, s.o.Now(), 24*time.Hour, maxRatingsPerDay) {
		return Refuse(429, "rate_limited", "%d avis par jour au plus.", maxRatingsPerDay)
	}
	now := ms(s.o.Now())
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		_, community, err := module(ctx, tx, id)
		if err != nil {
			return err
		}
		if !community {
			return Refuse(400, "not_community", "Seuls les modules communautaires reçoivent des avis.")
		}
		var owner sql.NullString
		_ = tx.QueryRowContext(ctx, `SELECT account_id FROM module_owners WHERE module = ?`, id).Scan(&owner)
		if owner.Valid && owner.String == who.Account.ID {
			return Refuse(403, "own_module", "Vous ne notez pas votre propre module.")
		}
		// A changed review keeps its state: one the team hid stays hidden.
		_, err = tx.ExecContext(ctx, `INSERT INTO ratings (id, account_id, module, stars, text, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (account_id, module) DO UPDATE SET stars = excluded.stars, text = excluded.text, updated_at = excluded.updated_at`,
			newID("rat_"), who.Account.ID, id, stars, text, now, now)
		return err
	})
}

// Unrate removes the account's review of a module.
func (s *Service) Unrate(ctx context.Context, who *Who, id string) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM ratings WHERE account_id = ? AND module = ?`, who.Account.ID, id)
		return err
	})
}

// AdminRating is a review as the team sees it.
type AdminRating struct {
	ID           string    `json:"id"`
	Module       string    `json:"module"`
	Name         string    `json:"name"`
	Stars        int       `json:"stars"`
	Text         string    `json:"text"`
	At           time.Time `json:"at"`
	Hidden       bool      `json:"hidden"`
	HiddenReason string    `json:"hidden_reason"`
}

// AdminRatings lists the reviews, the latest first; hidden filters when not nil.
func (s *Service) AdminRatings(ctx context.Context, hidden *bool) ([]AdminRating, error) {
	q := `SELECT r.id, r.module, a.name, r.stars, r.text, r.updated_at, r.hidden, r.hidden_reason FROM ratings r JOIN accounts a ON a.id = r.account_id`
	var args []any
	if hidden != nil {
		q += ` WHERE r.hidden = ?`
		args = append(args, *hidden)
	}
	rows, err := s.db.Reader().QueryContext(ctx, q+` ORDER BY r.updated_at DESC LIMIT 500`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AdminRating{}
	for rows.Next() {
		var r AdminRating
		var at int64
		if err := rows.Scan(&r.ID, &r.Module, &r.Name, &r.Stars, &r.Text, &at, &r.Hidden, &r.HiddenReason); err != nil {
			return nil, err
		}
		r.At = fromMS(at)
		out = append(out, r)
	}
	return out, rows.Err()
}

// HideRating hides a review, with a reason its author sees; show brings it back.
func (s *Service) HideRating(ctx context.Context, who *Who, id string, hide bool, reason string) error {
	reason = strings.TrimSpace(reason)
	if hide && (reason == "" || utf8.RuneCountInString(reason) > 500) {
		return Refuse(400, "reason", "Un motif de 500 caractères au plus.")
	}
	if !hide {
		reason = ""
	}
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		var module string
		if err := tx.QueryRowContext(ctx, `SELECT module FROM ratings WHERE id = ?`, id).Scan(&module); err == sql.ErrNoRows {
			return Refuse(404, "not_found", "Aucun avis de ce nom.")
		} else if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE ratings SET hidden = ?, hidden_reason = ? WHERE id = ?`, hide, reason, id); err != nil {
			return err
		}
		action := "rating.show"
		if hide {
			action = "rating.hide"
		}
		return s.audit(ctx, tx, who, action, id, module+" "+reason)
	})
}

// ----- reports -----

// Report categories and states.
var (
	reportCategories = []string{"security", "broken", "misleading", "rights", "other"}
	reportStates     = []string{"open", "in_progress", "resolved", "dismissed"}
)

// ReportTarget is what a report is about.
type ReportTarget struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ReportMessage is one exchange on a report.
type ReportMessage struct {
	From string    `json:"from"` // member, staff
	Text string    `json:"text"`
	At   time.Time `json:"at"`
}

// Report is a report as its author sees it.
type Report struct {
	ID        string          `json:"id"`
	Target    ReportTarget    `json:"target"`
	Category  string          `json:"category"`
	Text      string          `json:"text"`
	State     string          `json:"state"`
	CreatedAt time.Time       `json:"created_at"`
	UpdatedAt time.Time       `json:"updated_at"`
	Messages  []ReportMessage `json:"messages"`
}

// StaffReport adds who reported, null once the account is gone.
type StaffReport struct {
	Report
	Reporter *RoleRef `json:"reporter"`
}

// CreateReport reports a module or a review to the team.
func (s *Service) CreateReport(ctx context.Context, who *Who, kind, id, category, text string) (*Report, error) {
	if !contains(reportCategories, category) {
		return nil, Refuse(400, "category", "Choisissez un motif.")
	}
	text, err := cleanText(text, maxReportText, true)
	if err != nil {
		return nil, err
	}
	if !s.lim.take("report:"+who.Account.ID, s.o.Now(), 24*time.Hour, maxReportsPerDay) {
		return nil, Refuse(429, "rate_limited", "%d signalements par jour au plus.", maxReportsPerDay)
	}
	now := s.o.Now()
	r := &Report{ID: newID("rep_"), Target: ReportTarget{Kind: kind, ID: id}, Category: category, Text: text, State: "open",
		CreatedAt: now.UTC(), UpdatedAt: now.UTC(), Messages: []ReportMessage{}}
	err = s.db.WithTx(ctx, func(tx *sql.Tx) error {
		switch kind {
		case "module":
			name, _, err := module(ctx, tx, id)
			if err != nil {
				return err
			}
			r.Target.Name = name
		case "rating":
			var who, mod string
			err := tx.QueryRowContext(ctx, `SELECT a.name, coalesce(c.name, r.module) FROM ratings r JOIN accounts a ON a.id = r.account_id
				LEFT JOIN catalog c ON c.module = r.module WHERE r.id = ?`, id).Scan(&who, &mod)
			if err == sql.ErrNoRows {
				return Refuse(404, "not_found", "Aucun avis de ce nom.")
			}
			if err != nil {
				return err
			}
			r.Target.Name = "Avis de " + who + " sur " + mod
		default:
			return Refuse(400, "target", "On signale un module ou un avis.")
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO reports (id, reporter_id, target_kind, target_id, target_name, category, text, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, r.ID, who.Account.ID, kind, id, r.Target.Name, category, text, ms(now), ms(now))
		return err
	})
	if err != nil {
		return nil, err
	}
	return r, nil
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

const reportCols = `r.id, r.target_kind, r.target_id, r.target_name, r.category, r.text, r.state, r.created_at, r.updated_at, coalesce(r.reporter_id, ''), coalesce(a.name, '')`

func (s *Service) reports(ctx context.Context, where string, args ...any) ([]StaffReport, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT `+reportCols+` FROM reports r LEFT JOIN accounts a ON a.id = r.reporter_id `+where+` ORDER BY r.updated_at DESC LIMIT 500`, args...)
	if err != nil {
		return nil, err
	}
	out := []StaffReport{}
	for rows.Next() {
		var r StaffReport
		var c, u int64
		var rid, rname string
		if err := rows.Scan(&r.ID, &r.Target.Kind, &r.Target.ID, &r.Target.Name, &r.Category, &r.Text, &r.State, &c, &u, &rid, &rname); err != nil {
			rows.Close()
			return nil, err
		}
		r.CreatedAt, r.UpdatedAt, r.Messages = fromMS(c), fromMS(u), []ReportMessage{}
		if rid != "" {
			r.Reporter = &RoleRef{ID: rid, Name: rname}
		}
		out = append(out, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		m, err := s.db.Reader().QueryContext(ctx, `SELECT sender, text, at FROM report_messages WHERE report_id = ? ORDER BY id`, out[i].ID)
		if err != nil {
			return nil, err
		}
		for m.Next() {
			var x ReportMessage
			var at int64
			if err := m.Scan(&x.From, &x.Text, &at); err != nil {
				m.Close()
				return nil, err
			}
			x.At = fromMS(at)
			out[i].Messages = append(out[i].Messages, x)
		}
		m.Close()
	}
	return out, nil
}

// MyReports lists the account's reports.
func (s *Service) MyReports(ctx context.Context, who *Who) ([]Report, error) {
	list, err := s.reports(ctx, `WHERE r.reporter_id = ?`, who.Account.ID)
	out := make([]Report, len(list))
	for i := range list {
		out[i] = list[i].Report
	}
	return out, err
}

// MyReport gives one of the account's reports.
func (s *Service) MyReport(ctx context.Context, who *Who, id string) (*Report, error) {
	list, err := s.reports(ctx, `WHERE r.reporter_id = ? AND r.id = ?`, who.Account.ID, id)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, Refuse(404, "not_found", "Aucun signalement de ce nom.")
	}
	return &list[0].Report, nil
}

// StaffReports lists the reports in a state, "" for all.
func (s *Service) StaffReports(ctx context.Context, state string) ([]StaffReport, error) {
	if state == "" {
		return s.reports(ctx, "")
	}
	return s.reports(ctx, `WHERE r.state = ?`, state)
}

func (s *Service) staffReport(ctx context.Context, id string) (*StaffReport, error) {
	list, err := s.reports(ctx, `WHERE r.id = ?`, id)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, Refuse(404, "not_found", "Aucun signalement de ce nom.")
	}
	return &list[0], nil
}

func (s *Service) addReportMessage(ctx context.Context, tx *sql.Tx, id, from, text string) error {
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM report_messages WHERE report_id = ?`, id).Scan(&n); err != nil {
		return err
	}
	if n >= maxReportMessages {
		return Refuse(409, "too_many", "Trop de messages sur ce signalement.")
	}
	now := ms(s.o.Now())
	if _, err := tx.ExecContext(ctx, `INSERT INTO report_messages (report_id, sender, text, at) VALUES (?, ?, ?, ?)`, id, from, text, now); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE reports SET updated_at = ? WHERE id = ?`, now, id)
	return err
}

// SayOnReport adds the reporter's message.
func (s *Service) SayOnReport(ctx context.Context, who *Who, id, text string) (*Report, error) {
	text, err := cleanText(text, maxReportText, true)
	if err != nil {
		return nil, err
	}
	err = s.db.WithTx(ctx, func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM reports WHERE id = ? AND reporter_id = ?`, id, who.Account.ID).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return Refuse(404, "not_found", "Aucun signalement de ce nom.")
		}
		return s.addReportMessage(ctx, tx, id, "member", text)
	})
	if err != nil {
		return nil, err
	}
	return s.MyReport(ctx, who, id)
}

// HandleReport changes a report's state, writes to its author, or both. The
// author hears of it by mail.
func (s *Service) HandleReport(ctx context.Context, who *Who, id, state, message string) (*StaffReport, error) {
	if state != "" && !contains(reportStates, state) {
		return nil, Refuse(400, "state", "Un état parmi : ouvert, en cours, traité, écarté.")
	}
	message, err := cleanText(message, maxReportText, false)
	if err != nil {
		return nil, err
	}
	if state == "" && message == "" {
		return nil, Refuse(400, "empty", "Un état ou un message.")
	}
	var email, name, target string
	err = s.db.WithTx(ctx, func(tx *sql.Tx) error {
		var old string
		err := tx.QueryRowContext(ctx, `SELECT r.state, r.target_name, coalesce(a.email, ''), coalesce(a.name, '') FROM reports r
			LEFT JOIN accounts a ON a.id = r.reporter_id WHERE r.id = ?`, id).Scan(&old, &target, &email, &name)
		if err == sql.ErrNoRows {
			return Refuse(404, "not_found", "Aucun signalement de ce nom.")
		}
		if err != nil {
			return err
		}
		if state != "" && state != old {
			if _, err := tx.ExecContext(ctx, `UPDATE reports SET state = ?, updated_at = ? WHERE id = ?`, state, ms(s.o.Now()), id); err != nil {
				return err
			}
		} else {
			state = ""
		}
		if message != "" {
			if err := s.addReportMessage(ctx, tx, id, "staff", message); err != nil {
				return err
			}
		}
		detail := state
		if message != "" {
			detail = strings.TrimSpace(detail + " +message")
		}
		return s.audit(ctx, tx, who, "report.update", id, detail)
	})
	if err != nil {
		return nil, err
	}
	if email != "" && (state != "" || message != "") {
		words := map[string]string{"open": "ouvert", "in_progress": "en cours", "resolved": "traité", "dismissed": "écarté"}
		var b strings.Builder
		fmt.Fprintf(&b, "Bonjour %s,\n\nVotre signalement au sujet de « %s » a été lu par l'équipe de ProtoFlix.\n\n", name, target)
		if state != "" {
			fmt.Fprintf(&b, "Son état : %s.\n\n", words[state])
		}
		if message != "" {
			fmt.Fprintf(&b, "Le message de l'équipe :\n\n%s\n\n", message)
		}
		fmt.Fprintf(&b, "Le suivre et répondre : %s\n%s", s.Link("/compte/?signalement="+id), signature)
		s.Mail(email, "Votre signalement : une réponse de l'équipe", b.String())
	}
	return s.staffReport(ctx, id)
}
