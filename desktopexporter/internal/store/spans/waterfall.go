package spans

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/arrowread"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/queries"
)

// WaterfallColumn identifies a received attribute, not an SQL expression.
// Scalar fields already travel with the tree and do not need preview requests.
type WaterfallColumn struct {
	Source string `json:"source"`
	Key    string `json:"key"`
}

const maxWaterfallColumns = 64

func ValidateWaterfallColumns(columns []WaterfallColumn) error {
	if len(columns) > maxWaterfallColumns {
		return fmt.Errorf("columns supports at most %d entries: %w", maxWaterfallColumns, ErrInvalidTraceQuery)
	}
	for _, c := range columns {
		if _, err := waterfallColumnOwner(c.Source, "s"); err != nil {
			return err
		}
	}
	return nil
}

// User column choices select fixed suffixes; they never supply SQL identifiers.
func waterfallColumnOwner(source, owner string) (string, error) {
	switch source {
	case "span":
		return owner, nil
	case "resource":
		return owner + ".resource", nil
	case "scope":
		return owner + ".scope", nil
	default:
		return "", fmt.Errorf("invalid waterfall column source: %w", ErrInvalidTraceQuery)
	}
}

type waterfallSourceFlags struct {
	span     bool
	resource bool
	scope    bool
}

func collectWaterfallSources(columns []WaterfallColumn) (waterfallSourceFlags, error) {
	var flags waterfallSourceFlags
	for _, c := range columns {
		switch c.Source {
		case "span":
			flags.span = true
		case "resource":
			flags.resource = true
		case "scope":
			flags.scope = true
		default:
			return waterfallSourceFlags{}, fmt.Errorf("invalid waterfall column source: %w", ErrInvalidTraceQuery)
		}
	}
	return flags, nil
}

func waterfallSourcePartsAlias(source string) (string, error) {
	switch source {
	case "span":
		return "span_parts", nil
	case "resource":
		return "resource_parts", nil
	case "scope":
		return "scope_parts", nil
	default:
		return "", fmt.Errorf("invalid waterfall column source: %w", ErrInvalidTraceQuery)
	}
}

func waterfallPartsProjections(flags waterfallSourceFlags, owner string) []string {
	var exprs []string
	if flags.span {
		exprs = append(exprs, fmt.Sprintf(`variant_to_parquet_variant(variant_normalize(%s.attributes))::struct(metadata blob, value blob) as span_parts`, owner))
	}
	if flags.resource {
		exprs = append(exprs, fmt.Sprintf(`variant_to_parquet_variant(variant_normalize(%s.resource.attributes))::struct(metadata blob, value blob) as resource_parts`, owner))
	}
	if flags.scope {
		exprs = append(exprs, fmt.Sprintf(`variant_to_parquet_variant(variant_normalize(%s.scope.attributes))::struct(metadata blob, value blob) as scope_parts`, owner))
	}
	return exprs
}

func waterfallColumnExpressions(columns []WaterfallColumn, args []any, owner string) (string, string, []any, error) {
	if len(columns) == 0 {
		return "", "", args, nil
	}
	flags, err := collectWaterfallSources(columns)
	if err != nil {
		return "", "", nil, err
	}
	partsSQL := strings.Join(waterfallPartsProjections(flags, "t"), ", ")
	exprs := make([]string, 0, len(columns))
	for _, c := range columns {
		alias, err := waterfallSourcePartsAlias(c.Source)
		if err != nil {
			return "", "", nil, err
		}
		source, key := len(args)+1, len(args)+2
		args = append(args, c.Source, c.Key)
		exprs = append(exprs, fmt.Sprintf(`struct_pack(source := $%d::varchar, key := $%d::varchar,
		"values" := otel_native_attribute_previews(%s.%s.metadata, %s.%s.value, $%d::varchar))`, source, key, owner, alias, owner, alias, key))
	}
	return partsSQL, strings.Join(exprs, ","), args, nil
}

func columnPreviewsSQL(traceID string, columns []WaterfallColumn) (string, []any, error) {
	if err := ValidateWaterfallColumns(columns); err != nil {
		return "", nil, err
	}
	args := []any{traceID}
	if len(columns) == 0 {
		return `select ''::varchar as spanId, ''::varchar as source, ''::varchar as key, []::struct(valueType varchar, preview varchar)[] as "values" where false and try_cast($1 as uuid) is not null`, args, nil
	}
	flags, err := collectWaterfallSources(columns)
	if err != nil {
		return "", nil, err
	}
	spanProj := append([]string{"span_id_wire(s.span_id) as spanId"}, waterfallPartsProjections(flags, "s")...)
	branches := make([]string, 0, len(columns))
	for _, c := range columns {
		alias, err := waterfallSourcePartsAlias(c.Source)
		if err != nil {
			return "", nil, err
		}
		source, key := len(args)+1, len(args)+2
		args = append(args, c.Source, c.Key)
		branches = append(branches, fmt.Sprintf(
			`select ts.spanId, $%d::varchar as source, $%d::varchar as key, otel_native_attribute_previews(ts.%s.metadata, ts.%s.value, $%d::varchar) as "values" from trace_spans ts`,
			source, key, alias, alias, key,
		))
	}
	query := fmt.Sprintf(`with trace_spans as materialized (
	select %s
	from spans s
	where s.trace_id = try_cast($1 as uuid)
)
select spanId, source, key, "values"
from (
	%s
)
order by spanId, source, key`, strings.Join(spanProj, ", "), strings.Join(branches, "\n\tunion all\n\t"))
	return query, args, nil
}

// ColumnPreviewsArrow evaluates every requested column for the complete trace in
// one scan. Unselected keys remain in WaterfallArrow's independent catalogue.
func ColumnPreviewsArrow(ctx context.Context, db *sql.DB, traceID string, columns []WaterfallColumn) (*arrowread.Result, error) {
	query, args, err := columnPreviewsSQL(traceID, columns)
	if err != nil {
		return nil, err
	}
	return arrowread.Read(ctx, db, query, args...)
}

// GetArrow never resolves a span ID across traces.
func GetArrow(ctx context.Context, db *sql.DB, traceID string, spanID uint64) (*arrowread.Result, error) {
	query, err := queries.RenderArrow(queries.GetSpan, getTraceViewParams{MatchedExpr: "true"})
	if err != nil {
		return nil, err
	}
	return arrowread.Read(ctx, db, query, traceID, []uint64{spanID})
}
