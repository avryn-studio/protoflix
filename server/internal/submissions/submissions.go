// Package submissions is the submission service of the community catalogue (ADR
// 0039, reworked by ADR 0045): the .pfmod files that authors send, the automatic
// review at once, and the reviewers' decisions. Its authors are accounts of the
// site (package club) that accepted the authors' terms. It holds no signing key
// and writes nothing to the repository: a module accepted here is signed and
// published from the publisher's own machine (pfrepo community).
//
// Its rows are in the site's SQLite database, its files in the files folder.
package submissions

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"protoflix/server/internal/blueprint/review"
	"protoflix/server/internal/club"
)

// States of a submission.
const (
	AutoRefused = "auto_refused" // the automatic review refused it
	Pending     = "pending"      // waiting for the reviewer
	Changes     = "changes"      // the reviewer asked for changes
	Refused     = "refused"      // the reviewer refused it
	Accepted    = "accepted"     // to be signed and published by the publisher
	Published   = "published"
)

// Limits, against a flood or a full disk.
const (
	MaxFile              = 8 << 20
	maxAuthorBytes       = 50 << 20
	maxSubmissionsPerDay = 5
	maxMessage           = 4000
	maxMessages          = 200
)

// Message is one exchange between an author and the reviewer.
type Message struct {
	From string    `json:"from"` // author, reviewer
	Text string    `json:"text"`
	At   time.Time `json:"at"`
}

// Submission is one version of a module sent for review.
type Submission struct {
	ID        string         `json:"id"`
	Author    string         `json:"author"` // the account
	Module    string         `json:"module"`
	Version   string         `json:"version"`
	Name      string         `json:"name"`
	State     string         `json:"state"`
	Size      int64          `json:"size"`
	SHA256    string         `json:"sha256"`
	Report    *review.Report `json:"report"`
	Messages  []Message      `json:"messages"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
}

// Options of the service.
type Options struct {
	Review review.Options
}

// Service is safe for concurrent use.
type Service struct {
	c *club.Service
	o Options
}

func refuse(status int, code, format string, a ...any) error {
	return club.Refuse(status, code, format, a...)
}

// New builds the service on the site's accounts. An account deleted takes its
// files with it.
func New(c *club.Service, o Options) *Service {
	s := &Service{c: c, o: o}
	c.OnAccountDelete(func(ctx context.Context, accountID string) {
		ids, _ := s.ids(ctx, `SELECT id FROM submissions WHERE account_id = ?`, accountID)
		for _, id := range ids {
			_ = os.Remove(s.filePath(id))
		}
	})
	return s
}

func (s *Service) filePath(id string) string {
	return filepath.Join(s.c.Dir(), club.FilesDir, filepath.Base(id)+".pfmod")
}

func ms(t time.Time) int64 { return t.UnixMilli() }

func fromMS(v int64) time.Time { return time.UnixMilli(v).UTC() }

func (s *Service) ids(ctx context.Context, q string, args ...any) ([]string, error) {
	rows, err := s.c.DB().Reader().QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func newID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return "sub_" + hex.EncodeToString(b)
}

// Submit takes a module file from an author, reviews it at once, and keeps it.
func (s *Service) Submit(ctx context.Context, who *club.Who, r io.Reader) (*Submission, error) {
	a := who.Account
	if !a.Author() {
		return nil, refuse(403, "author_required", "Devenez d'abord auteur : acceptez les conditions des auteurs.")
	}
	now := s.c.Now()
	b, err := io.ReadAll(io.LimitReader(r, MaxFile+1))
	if err != nil {
		return nil, err
	}
	if len(b) > MaxFile {
		return nil, refuse(413, "too_large", "Un module de %d Mio au plus.", MaxFile>>20)
	}
	var day int
	var total int64
	if err := s.c.DB().Reader().QueryRowContext(ctx, `SELECT count(CASE WHEN created_at > ? THEN 1 END), coalesce(sum(size), 0) FROM submissions WHERE account_id = ?`,
		ms(now.Add(-24*time.Hour)), a.ID).Scan(&day, &total); err != nil {
		return nil, err
	}
	if day >= maxSubmissionsPerDay {
		return nil, refuse(429, "rate_limited", "%d envois par jour au plus.", maxSubmissionsPerDay)
	}
	if total+int64(len(b)) > maxAuthorBytes {
		return nil, refuse(413, "quota", "Vos envois dépassent %d Mio : retirez-en d'anciens.", maxAuthorBytes>>20)
	}
	rep, err := review.Archive(ctx, bytes.NewReader(b), s.o.Review)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(b)
	sub := &Submission{ID: newID(), Author: a.ID, Module: rep.Module, Version: rep.Version, Name: rep.Name, State: Pending,
		Size: int64(len(b)), SHA256: hex.EncodeToString(sum[:]), Report: rep, Messages: []Message{}, CreatedAt: now.UTC(), UpdatedAt: now.UTC()}
	if !rep.Passed {
		sub.State = AutoRefused
	}
	if sub.Name == "" {
		sub.Name = sub.Module
	}
	if err := os.WriteFile(s.filePath(sub.ID), b, 0o600); err != nil {
		return nil, err
	}
	report, _ := json.Marshal(rep)
	err = s.c.DB().WithTx(ctx, func(tx *sql.Tx) error {
		// A module id belongs to the first author who sends it, for all its versions.
		if rep.Module != "" {
			var owner sql.NullString
			err := tx.QueryRowContext(ctx, `SELECT account_id FROM module_owners WHERE module = ?`, rep.Module).Scan(&owner)
			if err == nil && owner.String != a.ID {
				return refuse(409, "module_taken", "Le module %s appartient à un autre auteur : choisissez un autre identifiant.", rep.Module)
			}
			if err != nil && err != sql.ErrNoRows {
				return err
			}
		}
		if sub.State == Pending {
			if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO module_owners (module, account_id) VALUES (?, ?)`, rep.Module, a.ID); err != nil {
				return err
			}
			// An older version still waiting is replaced by this one.
			old, err := tx.QueryContext(ctx, `SELECT id FROM submissions WHERE module = ? AND state IN (?, ?)`, rep.Module, Pending, Changes)
			if err != nil {
				return err
			}
			var replaced []string
			for old.Next() {
				var id string
				if err := old.Scan(&id); err != nil {
					old.Close()
					return err
				}
				replaced = append(replaced, id)
			}
			old.Close()
			for _, id := range replaced {
				if _, err := tx.ExecContext(ctx, `UPDATE submissions SET state = ?, updated_at = ? WHERE id = ?`, Refused, ms(now), id); err != nil {
					return err
				}
				if _, err := tx.ExecContext(ctx, `INSERT INTO submission_messages (submission_id, sender, text, at) VALUES (?, 'reviewer', ?, ?)`,
					id, "Remplacée par une version plus récente.", ms(now)); err != nil {
					return err
				}
			}
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO submissions (id, account_id, module, version, name, state, size, sha256, report, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, sub.ID, a.ID, sub.Module, sub.Version, sub.Name, sub.State, sub.Size, sub.SHA256, string(report), ms(now), ms(now))
		return err
	})
	if err != nil {
		_ = os.Remove(s.filePath(sub.ID))
		return nil, err
	}
	return sub, nil
}

const cols = `id, account_id, module, version, name, state, size, sha256, report, created_at, updated_at`

// query reads submissions; withReport reads their reports and messages too.
func (s *Service) query(ctx context.Context, withReport bool, where string, args ...any) ([]Submission, error) {
	rows, err := s.c.DB().Reader().QueryContext(ctx, `SELECT `+cols+` FROM submissions `+where, args...)
	if err != nil {
		return nil, err
	}
	out := []Submission{}
	for rows.Next() {
		var x Submission
		var report string
		var c, u int64
		if err := rows.Scan(&x.ID, &x.Author, &x.Module, &x.Version, &x.Name, &x.State, &x.Size, &x.SHA256, &report, &c, &u); err != nil {
			rows.Close()
			return nil, err
		}
		x.CreatedAt, x.UpdatedAt, x.Messages = fromMS(c), fromMS(u), []Message{}
		if withReport {
			_ = json.Unmarshal([]byte(report), &x.Report)
		}
		out = append(out, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		m, err := s.c.DB().Reader().QueryContext(ctx, `SELECT sender, text, at FROM submission_messages WHERE submission_id = ? ORDER BY id`, out[i].ID)
		if err != nil {
			return nil, err
		}
		for m.Next() {
			var x Message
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

// Of lists an author's submissions, the latest first.
func (s *Service) Of(ctx context.Context, accountID string) ([]Submission, error) {
	return s.query(ctx, true, `WHERE account_id = ? ORDER BY created_at DESC`, accountID)
}

// Get gives a submission; accountID, when not empty, must be its author.
func (s *Service) Get(ctx context.Context, id, accountID string) (*Submission, error) {
	list, err := s.query(ctx, true, `WHERE id = ?`, id)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 || (accountID != "" && list[0].Author != accountID) {
		return nil, refuse(404, "not_found", "Aucune soumission de ce nom.")
	}
	return &list[0], nil
}

// List gives the submissions in a state ("" for all), the oldest first: the queue.
// The list stays short: Get gives the report.
func (s *Service) List(ctx context.Context, state string) ([]Submission, error) {
	if state == "" {
		return s.query(ctx, false, `ORDER BY created_at`)
	}
	return s.query(ctx, false, `WHERE state = ? ORDER BY created_at`, state)
}

// Author is the author of a submission, for the reviewer.
type Author struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

// AuthorOf gives a submission's author, nil if the account is gone.
func (s *Service) AuthorOf(ctx context.Context, accountID string) *Author {
	a, err := s.c.Account(ctx, accountID)
	if err != nil {
		return nil
	}
	name := a.AuthorName
	if name == "" {
		name = a.Name
	}
	return &Author{ID: a.ID, Name: name, Email: a.Email}
}

// File opens a submission's module file.
func (s *Service) File(ctx context.Context, id string) (*os.File, error) {
	if _, err := s.Get(ctx, id, ""); err != nil {
		return nil, err
	}
	return os.Open(s.filePath(id))
}

// Say adds a message to a submission, from its author or a reviewer. A
// reviewer's word reaches the author by mail, who need not watch the page.
func (s *Service) Say(ctx context.Context, id string, who *club.Who, from, text string) error {
	text = strings.TrimSpace(text)
	if text == "" || len([]rune(text)) > maxMessage {
		return refuse(400, "text", "Un message de %d caractères au plus.", maxMessage)
	}
	// No control characters but line breaks and tabs: they would reach a reviewer's terminal (audit V1, 5.5).
	if !utf8.ValidString(text) || strings.ContainsFunc(text, func(r rune) bool {
		return r != '\n' && r != '\t' && (unicode.IsControl(r) || unicode.Is(unicode.Cf, r))
	}) {
		return refuse(400, "text", "Ce message contient des caractères invisibles ou de contrôle.")
	}
	sub, err := s.Get(ctx, id, "")
	if err != nil {
		return err
	}
	if from == "author" && sub.Author != who.Account.ID {
		return refuse(404, "not_found", "Aucune soumission de ce nom.")
	}
	if len(sub.Messages) >= maxMessages {
		return refuse(409, "too_many", "Trop de messages sur cette soumission.")
	}
	now := s.c.Now()
	err = s.c.DB().WithTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO submission_messages (submission_id, sender, text, at) VALUES (?, ?, ?, ?)`, id, from, text, ms(now)); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE submissions SET updated_at = ? WHERE id = ?`, ms(now), id); err != nil {
			return err
		}
		if from == "reviewer" {
			return s.c.Audit(ctx, tx, who, "submission.message", id, sub.Module+" "+sub.Version)
		}
		return nil
	})
	if err != nil || from != "reviewer" {
		return err
	}
	if a := s.AuthorOf(ctx, sub.Author); a != nil {
		body := fmt.Sprintf("Bonjour %s,\n\nLe relecteur vous écrit au sujet de %s %s :\n\n%s\n\nRépondre : %s\n\n-- \nProtoFlix — catalogue communautaire des modules\n",
			a.Name, sub.Module, sub.Version, text, s.c.Link("/compte/?soumission="+sub.ID))
		s.c.Mail(a.Email, "Votre module "+sub.Module+" : un message du relecteur", body)
	}
	return nil
}

// Decide records a reviewer's decision, and tells the author. Marking a
// submission published needs submissions.publish; the rest, submissions.review.
func (s *Service) Decide(ctx context.Context, who *club.Who, id, decision, message string) error {
	next := map[string]string{"accept": Accepted, "refuse": Refused, "changes": Changes, "published": Published}[decision]
	if next == "" {
		return refuse(400, "decision", "accept, refuse, changes or published")
	}
	perm := club.PermReview
	if next == Published {
		perm = club.PermPublish
	}
	if !who.Can(perm) {
		return refuse(403, "permission", "Il vous faut la permission %s.", perm)
	}
	message = strings.TrimSpace(message)
	if (next == Refused || next == Changes) && message == "" {
		return refuse(400, "message", "a refusal or a request for changes says why")
	}
	now := s.c.Now()
	var sub Submission
	err := s.c.DB().WithTx(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `SELECT id, account_id, module, version, name, state FROM submissions WHERE id = ?`, id).
			Scan(&sub.ID, &sub.Author, &sub.Module, &sub.Version, &sub.Name, &sub.State)
		if err == sql.ErrNoRows {
			return refuse(404, "not_found", "no such submission")
		}
		if err != nil {
			return err
		}
		allowed := map[string][]string{Accepted: {Pending, Changes}, Refused: {Pending, Changes, Accepted}, Changes: {Pending}, Published: {Accepted}}[next]
		if !slices.Contains(allowed, sub.State) {
			return refuse(409, "state", "a submission %s cannot become %s", sub.State, next)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE submissions SET state = ?, updated_at = ? WHERE id = ?`, next, ms(now), id); err != nil {
			return err
		}
		if message != "" {
			if _, err := tx.ExecContext(ctx, `INSERT INTO submission_messages (submission_id, sender, text, at) VALUES (?, 'reviewer', ?, ?)`, id, message, ms(now)); err != nil {
				return err
			}
		}
		if next == Published {
			if err := s.c.PublishModule(ctx, tx, sub.Module, sub.Name); err != nil {
				return err
			}
		}
		return s.c.Audit(ctx, tx, who, "submission."+decision, id, sub.Module+" "+sub.Version)
	})
	if err != nil {
		return err
	}
	a := s.AuthorOf(ctx, sub.Author)
	if a == nil {
		return nil
	}
	words := map[string]string{Accepted: "acceptée : elle sera publiée sous peu", Refused: "refusée", Changes: "à modifier", Published: "publiée dans le catalogue communautaire"}
	body := fmt.Sprintf("Bonjour %s,\n\nVotre soumission %s %s est %s.\n\n%s\n\nLe détail : %s\n\n-- \nProtoFlix — catalogue communautaire des modules\n",
		a.Name, sub.Module, sub.Version, words[next], message, s.c.Link("/compte/?soumission="+sub.ID))
	s.c.Mail(a.Email, "Votre module "+sub.Module+" : "+words[next], body)
	return nil
}
