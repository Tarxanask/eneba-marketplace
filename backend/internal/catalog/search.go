package catalog

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
)

const maxHits = 1000

// edits adds an edit-distance test for longer words. Trigrams are weak when the slip is near the start
// of a word ("baulders" shares little with "baldurs"); counting edits is not.
func edits(word, param string) string {
	k := 0
	switch {
	case len(word) >= 8:
		k = 2
	case len(word) >= 5:
		k = 1
	default:
		return ""
	}
	return fmt.Sprintf(` OR EXISTS (SELECT 1 FROM unnest(string_to_array(search_doc, ' ')) x WHERE levenshtein_less_equal(%s, x, %d) <= %d)`, param, k, k)
}

// Match is a resolved search: product ids, best first.
type Match struct {
	IDs   []int64
	Fuzzy bool // nothing matched as typed, these are the closest names
}

// Search resolves a query in up to three passes and stops at the first that finds something:
//
//  1. as typed:  every word appears in the title or aliases (partial words count)
//  2. typos:     every word is close to some word in the title (trigrams or a small edit distance)
//  3. loose:     the query as a whole is close to the game's name
//
// Passes rather than one blended score: if what you typed exists, typo guesses are only noise.
func (s *Service) Search(ctx context.Context, q string) (Match, error) {
	if len(q) > 100 {
		q = strings.ToValidUTF8(q[:100], "")
	}
	q = strings.ReplaceAll(q, "\x00", "")
	var norm string
	if err := s.DB.QueryRow(ctx, `SELECT search_norm($1)`, q).Scan(&norm); err != nil {
		return Match{}, err
	}
	words := strings.Fields(norm)
	if len(words) == 0 {
		return Match{}, nil
	}
	if len(words) > 8 {
		words = words[:8]
	}
	norm = strings.Join(words, " ")

	var exact, typo []string
	args := []any{norm}
	for _, w := range words {
		args = append(args, w)
		p := fmt.Sprintf("$%d", len(args))
		prefix := `' ' || search_doc LIKE '% ' || ` + p + ` || '%'`
		contains := `search_doc LIKE '%' || ` + p + ` || '%'`
		switch {
		case len(w) < 3: // "2", "of": anywhere inside a word would match everything
			exact, typo = append(exact, prefix), append(typo, prefix)
		case len(w) == 3:
			exact, typo = append(exact, contains), append(typo, "("+contains+" OR word_similarity("+p+", search_doc) >= 0.5)")
		default:
			exact, typo = append(exact, contains), append(typo, "("+contains+" OR word_similarity("+p+", search_doc) >= 0.4"+edits(w, p)+")")
		}
	}

	// Ranking inside a pass: exact name, then name prefix, then word start, then similarity, popularity last.
	const rank = `(game_norm = $1)::int * 4 + (game_norm LIKE $1 || '%')::int * 2
		+ (' ' || search_doc LIKE '% ' || $1 || '%')::int
		+ word_similarity($1, search_doc) + similarity($1, game_norm) + ln(popularity + 1) / 20`

	passes := []struct {
		where string
		args  []any
		fuzzy bool
		cut   float64
	}{
		{strings.Join(exact, " AND "), args, false, 0},
		// Letters missing a space ("eldenring") fail word by word but match as a whole.
		{"((" + strings.Join(typo, " AND ") + ") OR word_similarity($1, search_doc) >= 0.6)", args, true, 0.6},
		{"greatest(similarity($1, game_norm), word_similarity(game_norm, $1), word_similarity($1, search_doc)) >= 0.45", args[:1], true, 0.75},
	}
	for _, p := range passes {
		rows, err := s.DB.Query(ctx, fmt.Sprintf(`SELECT id, %s AS score FROM products WHERE %s
			ORDER BY score DESC, popularity DESC, id LIMIT %d`, rank, p.where, maxHits), p.args...)
		if err != nil {
			return Match{}, err
		}
		var m Match
		var id int64
		var score, best float64
		if _, err := pgx.ForEachRow(rows, []any{&id, &score}, func() error {
			best = max(best, score)
			if score >= best*p.cut { // drop the long tail of weak guesses
				m.IDs = append(m.IDs, id)
			}
			return nil
		}); err != nil {
			return Match{}, err
		}
		if len(m.IDs) > 0 {
			m.Fuzzy = p.fuzzy
			return m, nil
		}
	}
	return Match{}, nil
}
