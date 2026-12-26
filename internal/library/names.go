package library

// What folders and collections share: the rules of their names, and how a
// change to them is made.

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

var (
	ErrBadName   = errors.New("a name is one line of 1 to 200 characters, and that of a folder has no /")
	ErrNameTaken = errors.New("the name is already in use")
)

const maxNameRunes = 200

// cleanName returns a name as it is stored, and the key that tells names apart:
// two that differ only in case, or in how their accents are encoded, are one.
func cleanName(name string) (clean, key string, err error) {
	clean = norm.NFC.String(strings.TrimSpace(name))
	if clean == "" || !utf8.ValidString(clean) || utf8.RuneCountInString(clean) > maxNameRunes ||
		strings.ContainsFunc(clean, unicode.IsControl) {
		return "", "", ErrBadName
	}
	return clean, norm.NFC.String(strings.ToLower(clean)), nil
}

// organize makes a change to folders or collections in one transaction and
// reports it as op.
func (l *Library) organize(ctx context.Context, op string, edit func(*sql.Tx) error) error {
	if l.store == nil {
		return ErrReadOnly
	}
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := edit(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	l.changed("", op)
	return nil
}

// exists reports whether the query, a SELECT of this package, finds a row.
func exists(ctx context.Context, q querier, query string, args ...any) (there bool, err error) {
	err = q.QueryRowContext(ctx, "SELECT EXISTS ("+query+")", args...).Scan(&there)
	return there, err
}
