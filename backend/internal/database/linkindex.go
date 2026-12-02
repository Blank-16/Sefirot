package database

import (
	"context"
	"database/sql"
	"path"
	"sort"
	"strings"
)

// LinkIndex resolves the target of a wiki-link. A target is tried against, in
// order: the full path, the file name, the note title, and declared aliases.
// The first tier with any match decides; several matches in that tier make the
// link ambiguous and nothing is guessed.
type LinkIndex struct {
	tiers   [4]map[string][]string
	reverse map[string][]string
}

const (
	tierPath = iota
	tierBase
	tierTitle
	tierAlias
)

func newLinkIndex() *LinkIndex {
	li := &LinkIndex{reverse: map[string][]string{}}
	for i := range li.tiers {
		li.tiers[i] = map[string][]string{}
	}
	return li
}

func (d *Database) invalidateLinkIndex() {
	d.linkMu.Lock()
	d.linkVer++
	d.linkCache = nil
	d.linkMu.Unlock()
}

func (d *Database) LinkIndex(ctx context.Context) (*LinkIndex, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	d.linkMu.RLock()
	cached := d.linkCache
	ver := d.linkVer
	d.linkMu.RUnlock()
	if cached != nil {
		return cached, nil
	}

	tx, err := d.Reader.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	li, err := loadLinkIndex(ctx, tx)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}

	d.linkMu.Lock()
	if d.linkVer == ver {
		d.linkCache = li
	}
	d.linkMu.Unlock()
	return li, nil
}

type queryContexter interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

func loadLinkIndex(ctx context.Context, q queryContexter) (*LinkIndex, error) {
	li := newLinkIndex()
	rows, err := q.QueryContext(ctx, `SELECT path, title FROM notes ORDER BY path`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var p, title string
		if err := rows.Scan(&p, &title); err != nil {
			_ = rows.Close()
			return nil, err
		}
		li.addNote(p, title)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if err := li.loadAliases(ctx, q); err != nil {
		return nil, err
	}
	return li, nil
}

func normalizeTitle(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

func (li *LinkIndex) addNote(p, title string) {
	stem := strings.TrimSuffix(p, path.Ext(p))
	if slug := normalizeSlug(stem); slug != "" && slug != "." {
		li.add(tierPath, slug, p)
	}
	if slug := normalizeSlug(path.Base(stem)); slug != "" && slug != "." {
		li.add(tierBase, slug, p)
	}
	if t := normalizeTitle(title); t != "" {
		li.add(tierTitle, t, p)
	}
}

func (li *LinkIndex) loadAliases(ctx context.Context, q queryContexter) error {
	arows, err := q.QueryContext(ctx, `SELECT path, alias_slug FROM note_aliases ORDER BY path`)
	if err != nil {
		return err
	}
	defer arows.Close()
	for arows.Next() {
		var p, slug string
		if err := arows.Scan(&p, &slug); err != nil {
			return err
		}
		if slug = normalizeSlug(slug); slug != "" && slug != "." {
			li.add(tierAlias, slug, p)
		}
	}
	return arows.Err()
}

func (li *LinkIndex) add(tier int, key, notePath string) {
	for _, existing := range li.tiers[tier][key] {
		if existing == notePath {
			return
		}
	}
	li.tiers[tier][key] = append(li.tiers[tier][key], notePath)
	for _, existing := range li.reverse[notePath] {
		if existing == key {
			return
		}
	}
	li.reverse[notePath] = append(li.reverse[notePath], key)
}

func (li *LinkIndex) resolvingSlugs(notePath string) []string {
	candidates := li.reverse[notePath]
	if len(candidates) == 0 {
		return nil
	}
	out := make([]string, 0, len(candidates))
	for _, slug := range candidates {
		if target, _ := li.Resolve(slug); target == notePath {
			out = append(out, slug)
		}
	}
	return out
}

// Resolve returns the target note, or the sorted candidates when ambiguous.
// With no match both results are empty.
func (li *LinkIndex) Resolve(target string) (string, []string) {
	slug := normalizeSlug(target)
	titleKey := normalizeTitle(target)
	if (slug == "" || slug == ".") && titleKey == "" {
		return "", nil
	}
	for tier := range li.tiers {
		key := slug
		if tier == tierTitle {
			key = titleKey
		}
		if key == "" || (tier != tierTitle && key == ".") {
			continue
		}
		if found := li.tiers[tier][key]; len(found) == 1 {
			return found[0], nil
		} else if len(found) > 1 {
			c := append([]string(nil), found...)
			sort.Strings(c)
			return "", c
		}
	}
	return "", nil
}
