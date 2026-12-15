//go:build evals

package evals

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction"
)

const (
	// AnnotationScopeExperiment targets a single imported evaluation run (evaluation = '').
	AnnotationScopeExperiment = "experiment"

	// AnnotationScopeCase targets a canonical benchmark case within an evaluation.
	AnnotationScopeCase = "case"

	// MaxEvalTagRunes bounds normalized local tag length in Unicode code points.
	MaxEvalTagRunes = 48

	// MaxEvalNoteRunes bounds trimmed local note length in Unicode code points.
	MaxEvalNoteRunes = 2000
)

var (
	// ErrInvalidEvalAnnotationScope reports an unknown scope kind or empty scope key.
	ErrInvalidEvalAnnotationScope = errors.New("invalid evaluation annotation scope")

	// ErrInvalidEvalTag reports an empty, control-character, or overlong tag.
	ErrInvalidEvalTag = errors.New("invalid evaluation tag")

	// ErrEvalNoteTooLong reports a trimmed note exceeding MaxEvalNoteRunes.
	ErrEvalNoteTooLong = errors.New("evaluation note exceeds maximum length")

	// ErrAnnotationTargetNotFound reports an annotation target missing from stored evaluations.
	ErrAnnotationTargetNotFound = errors.New("evaluation annotation target not found")
)

// EvalTagMutationResult reports the normalized tag list after adding or removing a tag.
type EvalTagMutationResult struct {
	ScopeKind  string   `json:"scopeKind"`
	Evaluation string   `json:"evaluation"`
	ScopeKey   string   `json:"scopeKey"`
	Tags       []string `json:"tags"`
	Tag        string   `json:"tag,omitempty"`
	UpdatedAt  int64    `json:"updatedAt"`
}

// EvalNoteMutationResult reports the trimmed note after saving or clearing a note.
type EvalNoteMutationResult struct {
	ScopeKind  string `json:"scopeKind"`
	Evaluation string `json:"evaluation"`
	ScopeKey   string `json:"scopeKey"`
	Note       string `json:"note"`
	UpdatedAt  int64  `json:"updatedAt"`
}

// EvalTagSummary summarizes usage for one local tag and scope kind.
type EvalTagSummary struct {
	Tag        string `json:"tag"`
	ScopeKind  string `json:"scopeKind"`
	Count      int64  `json:"count"`
	LastUsedAt int64  `json:"lastUsedAt"`
}

// EvalTagListResult lists local tags ordered by usage count and recency.
type EvalTagListResult struct {
	Tags []EvalTagSummary `json:"tags"`
}

func validateRawEvalTag(raw string) error {
	if !utf8.ValidString(raw) {
		return ErrInvalidEvalTag
	}
	for _, ch := range raw {
		if unicode.IsControl(ch) {
			return ErrInvalidEvalTag
		}
	}
	return nil
}

func resolveAnnotationRedactor(r *redaction.Redactor) (*redaction.Redactor, error) {
	if r != nil {
		return r, nil
	}
	return redaction.Default()
}

// NormalizeEvalTag collapses internal whitespace, trims ends, lowercases, and enforces length and control-character checks.
func NormalizeEvalTag(raw string) (string, error) {
	if err := validateRawEvalTag(raw); err != nil {
		return "", err
	}
	collapsed := strings.Join(strings.Fields(raw), " ")
	norm := strings.ToLower(collapsed)
	n := utf8.RuneCountInString(norm)
	if n < 1 || n > MaxEvalTagRunes {
		return "", ErrInvalidEvalTag
	}
	return norm, nil
}

// NormalizeEvalNote trims surrounding whitespace and enforces MaxEvalNoteRunes.
func NormalizeEvalNote(raw string) (string, error) {
	if !utf8.ValidString(raw) {
		return "", ErrEvalNoteTooLong
	}
	norm := strings.TrimSpace(raw)
	if utf8.RuneCountInString(norm) > MaxEvalNoteRunes {
		return "", ErrEvalNoteTooLong
	}
	return norm, nil
}

func resolveAnnotationTarget(
	ctx context.Context,
	tx *sql.Tx,
	scopeKind, evaluation, scopeKey string,
	allowExistingAnnotation bool,
) (string, string, string, error) {
	kind := strings.TrimSpace(scopeKind)
	key := strings.TrimSpace(scopeKey)
	evalName := strings.TrimSpace(evaluation)
	if key == "" {
		return "", "", "", ErrInvalidEvalAnnotationScope
	}

	switch kind {
	case AnnotationScopeExperiment:
		evalName = ""
		if canon, err := normalizeCanonicalUUID(key, ErrInvalidEvalAnnotationScope); err == nil {
			key = canon
		}
		var exists bool
		if err := tx.QueryRowContext(ctx, `select exists(select 1 from eval_experiments where id::varchar = $1)`, key).Scan(&exists); err != nil {
			return "", "", "", err
		}
		if !exists {
			return "", "", "", ErrAnnotationTargetNotFound
		}
		return kind, evalName, key, nil

	case AnnotationScopeCase:
		var exists bool
		err := tx.QueryRowContext(ctx, `
			select exists(
				select 1
				from eval_experiments e
				join eval_cases c on c.experiment_id = e.id
				where trim(e.evaluation) = $1
				  and coalesce(nullif(trim(c.source_case_id), ''), c.id::varchar) = $2
			)`, evalName, key).Scan(&exists)
		if err != nil {
			return "", "", "", err
		}
		if !exists {
			if canon, uErr := normalizeCanonicalUUID(key, ErrInvalidCaseID); uErr == nil {
				err = tx.QueryRowContext(ctx, `
					select exists(
						select 1
						from eval_experiments e
						join eval_cases c on c.experiment_id = e.id
						where trim(e.evaluation) = $1
						  and nullif(trim(c.source_case_id), '') is null
						  and c.id = $2::uuid
					)`, evalName, canon).Scan(&exists)
				if err != nil {
					return "", "", "", err
				}
				if exists {
					key = canon
				}
			}
		}
		if !exists && allowExistingAnnotation {
			err = tx.QueryRowContext(ctx, `
				select exists(
					select 1 from eval_tags where scope_kind = 'case' and evaluation = $1 and scope_key = $2
				) or exists(
					select 1 from eval_notes where scope_kind = 'case' and evaluation = $1 and scope_key = $2
				)`, evalName, key).Scan(&exists)
			if err != nil {
				return "", "", "", err
			}
		}
		if !exists {
			return "", "", "", ErrAnnotationTargetNotFound
		}
		return kind, evalName, key, nil

	default:
		return "", "", "", ErrInvalidEvalAnnotationScope
	}
}

func readTargetTagsTx(ctx context.Context, tx *sql.Tx, scopeKind, evaluation, scopeKey string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `
		select tag
		from eval_tags
		where scope_kind = $1 and evaluation = $2 and scope_key = $3
		order by tag asc`, scopeKind, evaluation, scopeKey)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tags := []string{}
	for rows.Next() {
		var tag string
		if sErr := rows.Scan(&tag); sErr != nil {
			return nil, sErr
		}
		tags = append(tags, tag)
	}
	return tags, rows.Err()
}

// AddTag normalizes and attaches one local tag to an existing experiment or case target.
func AddTag(ctx context.Context, db *sql.DB, scopeKind, evaluation, scopeKey, tag string) (EvalTagMutationResult, error) {
	return AddTagWithRedactor(ctx, db, scopeKind, evaluation, scopeKey, tag, nil)
}

// AddTagWithRedactor redacts, normalizes, and attaches one local tag to an existing experiment or case target.
func AddTagWithRedactor(ctx context.Context, db *sql.DB, scopeKind, evaluation, scopeKey, tag string, redactor *redaction.Redactor) (EvalTagMutationResult, error) {
	if err := validateRawEvalTag(tag); err != nil {
		return EvalTagMutationResult{}, err
	}
	activeRedactor, err := resolveAnnotationRedactor(redactor)
	if err != nil {
		return EvalTagMutationResult{}, err
	}
	normTag, err := NormalizeEvalTag(activeRedactor.String(tag))
	if err != nil {
		return EvalTagMutationResult{}, err
	}
	if strings.TrimSpace(scopeKey) == "" || (strings.TrimSpace(scopeKind) != AnnotationScopeExperiment && strings.TrimSpace(scopeKind) != AnnotationScopeCase) {
		return EvalTagMutationResult{}, ErrInvalidEvalAnnotationScope
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return EvalTagMutationResult{}, err
	}
	defer tx.Rollback()

	kind, evalName, key, err := resolveAnnotationTarget(ctx, tx, scopeKind, evaluation, scopeKey, false)
	if err != nil {
		return EvalTagMutationResult{}, err
	}

	nowMs := time.Now().UnixMilli()
	if _, err := tx.ExecContext(ctx, `
		insert into eval_tags (scope_kind, evaluation, scope_key, tag, created_at)
		values ($1, $2, $3, $4, $5)
		on conflict (scope_kind, evaluation, scope_key, tag) do nothing`,
		kind, evalName, key, normTag, nowMs,
	); err != nil {
		return EvalTagMutationResult{}, err
	}

	tags, err := readTargetTagsTx(ctx, tx, kind, evalName, key)
	if err != nil {
		return EvalTagMutationResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return EvalTagMutationResult{}, err
	}
	return EvalTagMutationResult{
		ScopeKind:  kind,
		Evaluation: evalName,
		ScopeKey:   key,
		Tags:       tags,
		Tag:        normTag,
		UpdatedAt:  nowMs,
	}, nil
}

// RemoveTag detaches one local tag from an experiment or case target.
func RemoveTag(ctx context.Context, db *sql.DB, scopeKind, evaluation, scopeKey, tag string) (EvalTagMutationResult, error) {
	return RemoveTagWithRedactor(ctx, db, scopeKind, evaluation, scopeKey, tag, nil)
}

// RemoveTagWithRedactor detaches one local tag from an experiment or case target, matching a legacy raw tag before its redacted form.
func RemoveTagWithRedactor(ctx context.Context, db *sql.DB, scopeKind, evaluation, scopeKey, tag string, redactor *redaction.Redactor) (EvalTagMutationResult, error) {
	if err := validateRawEvalTag(tag); err != nil {
		return EvalTagMutationResult{}, err
	}
	activeRedactor, err := resolveAnnotationRedactor(redactor)
	if err != nil {
		return EvalTagMutationResult{}, err
	}
	normRaw, rawErr := NormalizeEvalTag(tag)
	normRedacted, redErr := NormalizeEvalTag(activeRedactor.String(tag))
	if rawErr != nil && redErr != nil {
		return EvalTagMutationResult{}, ErrInvalidEvalTag
	}
	if strings.TrimSpace(scopeKey) == "" || (strings.TrimSpace(scopeKind) != AnnotationScopeExperiment && strings.TrimSpace(scopeKind) != AnnotationScopeCase) {
		return EvalTagMutationResult{}, ErrInvalidEvalAnnotationScope
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return EvalTagMutationResult{}, err
	}
	defer tx.Rollback()

	kind, evalName, key, err := resolveAnnotationTarget(ctx, tx, scopeKind, evaluation, scopeKey, true)
	if err != nil {
		return EvalTagMutationResult{}, err
	}

	nowMs := time.Now().UnixMilli()
	deleteTag := ""
	if rawErr == nil {
		var rawExists bool
		if err := tx.QueryRowContext(ctx, `
			select exists(
				select 1 from eval_tags
				where scope_kind = $1 and evaluation = $2 and scope_key = $3 and tag = $4
			)`,
			kind, evalName, key, normRaw,
		).Scan(&rawExists); err != nil {
			return EvalTagMutationResult{}, err
		}
		if rawExists {
			deleteTag = normRaw
		}
	}
	if deleteTag == "" && redErr == nil && (rawErr != nil || normRedacted != normRaw) {
		deleteTag = normRedacted
	}
	if deleteTag != "" {
		if _, err := tx.ExecContext(ctx, `
			delete from eval_tags
			where scope_kind = $1 and evaluation = $2 and scope_key = $3 and tag = $4`,
			kind, evalName, key, deleteTag,
		); err != nil {
			return EvalTagMutationResult{}, err
		}
	}

	tags, err := readTargetTagsTx(ctx, tx, kind, evalName, key)
	if err != nil {
		return EvalTagMutationResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return EvalTagMutationResult{}, err
	}
	return EvalTagMutationResult{
		ScopeKind:  kind,
		Evaluation: evalName,
		ScopeKey:   key,
		Tags:       tags,
		UpdatedAt:  nowMs,
	}, nil
}

// SetNote saves a trimmed note or deletes the note row when empty.
func SetNote(ctx context.Context, db *sql.DB, scopeKind, evaluation, scopeKey, note string) (EvalNoteMutationResult, error) {
	return SetNoteWithRedactor(ctx, db, scopeKind, evaluation, scopeKey, note, nil)
}

// SetNoteWithRedactor redacts and saves a trimmed note or deletes the note row when empty.
func SetNoteWithRedactor(ctx context.Context, db *sql.DB, scopeKind, evaluation, scopeKey, note string, redactor *redaction.Redactor) (EvalNoteMutationResult, error) {
	if strings.TrimSpace(scopeKey) == "" || (strings.TrimSpace(scopeKind) != AnnotationScopeExperiment && strings.TrimSpace(scopeKind) != AnnotationScopeCase) {
		return EvalNoteMutationResult{}, ErrInvalidEvalAnnotationScope
	}
	if !utf8.ValidString(note) {
		return EvalNoteMutationResult{}, ErrEvalNoteTooLong
	}
	activeRedactor, err := resolveAnnotationRedactor(redactor)
	if err != nil {
		return EvalNoteMutationResult{}, err
	}
	normNote, err := NormalizeEvalNote(activeRedactor.String(note))
	if err != nil {
		return EvalNoteMutationResult{}, err
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return EvalNoteMutationResult{}, err
	}
	defer tx.Rollback()

	kind, evalName, key, err := resolveAnnotationTarget(ctx, tx, scopeKind, evaluation, scopeKey, normNote == "")
	if err != nil {
		return EvalNoteMutationResult{}, err
	}

	nowMs := time.Now().UnixMilli()
	if normNote == "" {
		if _, err := tx.ExecContext(ctx, `
			delete from eval_notes
			where scope_kind = $1 and evaluation = $2 and scope_key = $3`,
			kind, evalName, key,
		); err != nil {
			return EvalNoteMutationResult{}, err
		}
	} else {
		if _, err := tx.ExecContext(ctx, `
			insert into eval_notes (scope_kind, evaluation, scope_key, note, updated_at)
			values ($1, $2, $3, $4, $5)
			on conflict (scope_kind, evaluation, scope_key) do update set
				note = excluded.note,
				updated_at = excluded.updated_at`,
			kind, evalName, key, normNote, nowMs,
		); err != nil {
			return EvalNoteMutationResult{}, err
		}
	}

	if err := tx.Commit(); err != nil {
		return EvalNoteMutationResult{}, err
	}
	return EvalNoteMutationResult{
		ScopeKind:  kind,
		Evaluation: evalName,
		ScopeKey:   key,
		Note:       normNote,
		UpdatedAt:  nowMs,
	}, nil
}

// ListTags returns distinct local tags and usage counts, optionally filtered to one evaluation.
func ListTags(ctx context.Context, db *sql.DB, evaluation string) (EvalTagListResult, error) {
	evalName := strings.TrimSpace(evaluation)
	rows, err := db.QueryContext(ctx, `
		select t.tag,
		       t.scope_kind,
		       count(*)::bigint as count,
		       max(t.created_at)::bigint as last_used_at
		from eval_tags t
		left join eval_experiments e
		  on t.scope_kind = 'experiment'
		 and t.scope_key = e.id::varchar
		where ($1 = ''
			or (t.scope_kind = 'case' and t.evaluation = $1)
			or (t.scope_kind = 'experiment' and trim(coalesce(e.evaluation, '')) = $1))
		group by t.tag, t.scope_kind
		order by count desc, last_used_at desc, t.tag asc, t.scope_kind asc`, evalName)
	if err != nil {
		return EvalTagListResult{}, err
	}
	defer rows.Close()

	tags := []EvalTagSummary{}
	for rows.Next() {
		var entry EvalTagSummary
		if sErr := rows.Scan(&entry.Tag, &entry.ScopeKind, &entry.Count, &entry.LastUsedAt); sErr != nil {
			return EvalTagListResult{}, sErr
		}
		tags = append(tags, entry)
	}
	if err := rows.Err(); err != nil {
		return EvalTagListResult{}, err
	}
	return EvalTagListResult{Tags: tags}, nil
}
