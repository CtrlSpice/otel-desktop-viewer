package search

import (
	"database/sql"
	"math"
	"strings"
	"testing"

	_ "github.com/duckdb/duckdb-go/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseQueryTree(t *testing.T) {
	tests := []struct {
		name     string
		input    any
		expected *QueryNode
		wantErr  bool
	}{
		{
			name: "simple condition",
			input: map[string]any{
				"id":   "query-1",
				"type": "condition",
				"query": map[string]any{
					"field": map[string]any{
						"name":           "service.name",
						"searchScope":    "attribute",
						"attributeScope": "resource",
					},
					"fieldOperator": "CONTAINS",
					"value":         "sample",
				},
			},
			expected: &QueryNode{
				ID:   "query-1",
				Type: "condition",
				Query: &Query{
					Field: &FieldDefinition{
						Name:           "service.name",
						SearchScope:    "attribute",
						AttributeScope: "resource",
					},
					FieldOperator: "CONTAINS",
					Value:         "sample",
				},
			},
		},
		{
			name: "group with AND operator",
			input: map[string]any{
				"id":   "query-2",
				"type": "group",
				"group": map[string]any{
					"logicalOperator": "AND",
					"children": []any{
						map[string]any{
							"id":   "query-3",
							"type": "condition",
							"query": map[string]any{
								"field": map[string]any{
									"name":           "service.name",
									"searchScope":    "attribute",
									"attributeScope": "resource",
								},
								"fieldOperator": "=",
								"value":         "frontend",
							},
						},
					},
				},
			},
			expected: &QueryNode{
				ID:   "query-2",
				Type: "group",
				Group: &QueryGroup{
					LogicalOperator: "AND",
					Children: []QueryNode{
						{
							ID:   "query-3",
							Type: "condition",
							Query: &Query{
								Field: &FieldDefinition{
									Name:           "service.name",
									SearchScope:    "attribute",
									AttributeScope: "resource",
								},
								FieldOperator: "=",
								Value:         "frontend",
							},
						},
					},
				},
			},
		},
		{
			name:    "invalid JSON",
			input:   "invalid json",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := ParseQueryTree(tt.input)
			if tt.wantErr {
				assert.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestBuildOperatorCondition(t *testing.T) {
	tests := []struct {
		name           string
		expression     string
		fieldName      string
		operator       string
		value          string
		expectedSQL    string
		expectedParams []NamedParam
		wantErr        bool
	}{
		{
			name:           "equality operator",
			expression:     "Name",
			operator:       "=",
			value:          "test-span",
			expectedSQL:    "Name = $3",
			expectedParams: []NamedParam{{"value_2", "test-span"}},
		},
		{
			name:           "contains operator",
			expression:     "Name",
			operator:       "CONTAINS",
			value:          "test",
			expectedSQL:    `Name like $3 escape '\'`,
			expectedParams: []NamedParam{{"value_2", "%test%"}},
		},
		{
			name:           "starts with operator",
			expression:     "Name",
			operator:       "^",
			value:          "test",
			expectedSQL:    `Name like $3 escape '\'`,
			expectedParams: []NamedParam{{"value_2", "test%"}},
		},
		{
			name:           "ends with operator",
			expression:     "Name",
			operator:       "$",
			value:          "span",
			expectedSQL:    `Name like $3 escape '\'`,
			expectedParams: []NamedParam{{"value_2", "%span"}},
		},
		{
			name:           "not contains operator",
			expression:     "Name",
			operator:       "NOT CONTAINS",
			value:          "test",
			expectedSQL:    `Name not like $3 escape '\'`,
			expectedParams: []NamedParam{{"value_2", "%test%"}},
		},
		{
			name:           "contains escapes LIKE wildcards and backslash",
			expression:     "Name",
			operator:       "CONTAINS",
			value:          `100%_a\b`,
			expectedSQL:    `Name like $3 escape '\'`,
			expectedParams: []NamedParam{{"value_2", `%100\%\_a\\b%`}},
		},
		{
			name:           "IN operator",
			expression:     "Name",
			operator:       "IN",
			value:          `["test1","test2","test3"]`,
			expectedSQL:    "Name in $3",
			expectedParams: []NamedParam{{"value_2", []any{"test1", "test2", "test3"}}},
		},
		{
			name:       "<> operator is rejected with != hint",
			expression: "Name",
			operator:   "<>",
			value:      "test",
			wantErr:    true,
		},
		{
			name:       "LIKE operator is rejected",
			expression: "Name",
			operator:   "LIKE",
			value:      "SELECT%",
			wantErr:    true,
		},
		{
			name:       "NOT LIKE operator is rejected",
			expression: "Name",
			operator:   "NOT LIKE",
			value:      "SELECT%",
			wantErr:    true,
		},
		{
			// Null checks use dedicated operators rather than a sentinel value.
			name:           "IS NULL operator",
			expression:     "Name",
			operator:       "IS NULL",
			value:          "",
			expectedSQL:    "Name is null",
			expectedParams: nil,
		},
		{
			name:           "IS NOT NULL operator",
			expression:     "Name",
			operator:       "IS NOT NULL",
			value:          "",
			expectedSQL:    "Name is not null",
			expectedParams: nil,
		},
		{
			// The literal string NULL remains an ordinary equality value.
			name:           "the literal string NULL is searchable",
			expression:     "Name",
			operator:       "=",
			value:          "NULL",
			expectedSQL:    "Name = $3",
			expectedParams: []NamedParam{{"value_2", "NULL"}},
		},
		{
			// DuckDB's regexp_full_match requires a full-string match (~ is partial).
			name:           "REGEXP maps to regexp_full_match",
			expression:     "Name",
			operator:       "REGEXP",
			value:          "foo.*",
			expectedSQL:    "regexp_full_match(Name, $3)",
			expectedParams: []NamedParam{{"value_2", "foo.*"}},
		},
		{
			name:           "NOT REGEXP maps to negated regexp_full_match",
			expression:     "Name",
			operator:       "NOT REGEXP",
			value:          "foo.*",
			expectedSQL:    "not regexp_full_match(Name, $3)",
			expectedParams: []NamedParam{{"value_2", "foo.*"}},
		},
		{
			// A JSON array element may contain a comma.
			name:           "JSON array value with an embedded comma",
			expression:     "Name",
			operator:       "IN",
			value:          `["a,b","c"]`,
			expectedSQL:    "Name in $3",
			expectedParams: []NamedParam{{"value_2", []any{"a,b", "c"}}},
		},
		{
			name:       "IN rejects pseudo-array",
			expression: "Name",
			operator:   "IN",
			value:      "[test1,test2]",
			wantErr:    true,
		},
		{
			name:       "IN rejects null elements",
			expression: "Name",
			operator:   "IN",
			value:      `["value",null]`,
			wantErr:    true,
		},
		{
			name:       "unsupported operator",
			expression: "Name",
			operator:   "UNSUPPORTED",
			value:      "test",
			wantErr:    true,
		},
		{
			name:       "invalid REGEXP rejects as invalid query",
			expression: "Name",
			operator:   "REGEXP",
			value:      "[unclosed",
			wantErr:    true,
		},
		{
			name:       "invalid NOT REGEXP rejects as invalid query",
			expression: "Name",
			operator:   "NOT REGEXP",
			value:      "(unclosed",
			wantErr:    true,
		},
		{
			name:           "placeholder expression equality",
			expression:     "s.SearchText {COND}",
			operator:       "=",
			value:          "test",
			expectedSQL:    "s.SearchText = $3",
			expectedParams: []NamedParam{{"value_2", "test"}},
		},
		{
			name:           "placeholder expression CONTAINS",
			expression:     "s.SearchText {COND}",
			operator:       "CONTAINS",
			value:          "test",
			expectedSQL:    `s.SearchText like $3 escape '\'`,
			expectedParams: []NamedParam{{"value_2", "%test%"}},
		},
		{
			name:           "placeholder expression IS NULL",
			expression:     "s.SearchText {COND}",
			operator:       "IS NULL",
			value:          "",
			expectedSQL:    "s.SearchText is null",
			expectedParams: nil,
		},
		{
			name:           "placeholder expression REGEXP",
			expression:     "s.SearchText {COND}",
			operator:       "REGEXP",
			value:          "foo.*",
			expectedSQL:    "regexp_full_match(s.SearchText, $3)",
			expectedParams: []NamedParam{{"value_2", "foo.*"}},
		},
		{
			name:           "placeholder expression NOT REGEXP",
			expression:     "s.SearchText {COND}",
			operator:       "NOT REGEXP",
			value:          "foo.*",
			expectedSQL:    "not regexp_full_match(s.SearchText, $3)",
			expectedParams: []NamedParam{{"value_2", "foo.*"}},
		},
		{
			name:        "wire ID field strips dashes and lowercases",
			expression:  "replace(l.trace_id::varchar, '-', '')",
			fieldName:   "traceId",
			operator:    "=",
			value:       "ABCD-0000-0000-0000-000000000001",
			expectedSQL: "replace(l.trace_id::varchar, '-', '') = $3",
			expectedParams: []NamedParam{
				{"value_2", "abcd000000000000000000000001"},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			params := []NamedParam{
				{"time_start", int64(1000)},
				{"time_end", int64(2000)},
			}

			query := &Query{
				Field:         &FieldDefinition{Type: "", Name: tt.fieldName},
				FieldOperator: tt.operator,
				Value:         tt.value,
			}

			resolved := Text(tt.expression)
			if tt.fieldName == "traceId" {
				resolved = WireID(tt.expression)
			}
			sql, err := BuildOperatorCondition(resolved, query, &params)
			assert.Equal(t, tt.operator, query.FieldOperator)
			assert.Equal(t, tt.value, query.Value)
			if tt.wantErr {
				assert.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.expectedSQL, sql)

			expected := []NamedParam{
				{"time_start", int64(1000)},
				{"time_end", int64(2000)},
			}
			expected = append(expected, tt.expectedParams...)
			assert.Equal(t, expected, params)
		})
	}
}

func TestAttributeNumericOperands(t *testing.T) {
	t.Run("int64 scalar remains exact above 2^53", func(t *testing.T) {
		params := []NamedParam{}
		condition, err := BuildOperatorCondition(
			AttributeExpression("a.value::bigint", "int64", AttributeSignedIntegerOperand),
			&Query{FieldOperator: ">", Value: "9007199254740993"},
			&params,
		)
		require.NoError(t, err)
		assert.Equal(t, "a.value::bigint > $1", condition)
		assert.Equal(t, []NamedParam{{"value_0", int64(9_007_199_254_740_993)}}, params)
	})

	t.Run("int64 rejects a fractional operand", func(t *testing.T) {
		_, err := BuildOperatorCondition(
			AttributeExpression("a.value::bigint", "int64", AttributeSignedIntegerOperand),
			&Query{FieldOperator: "=", Value: "42.5"},
			&[]NamedParam{},
		)
		assert.ErrorIs(t, err, ErrInvalidQuery)
	})

	t.Run("double membership binds typed values and wire bits", func(t *testing.T) {
		params := []NamedParam{}
		condition, err := BuildOperatorCondition(
			AttributeExpression("a.value::double", "double", AttributeDoubleOperand),
			&Query{FieldOperator: "IN", Value: `["1.5","0x8000000000000000"]`},
			&params,
		)
		require.NoError(t, err)
		assert.Equal(t, "a.value::double in cast($1 as double[])", condition)
		require.Len(t, params, 1)
		values := params[0].Value.([]any)
		assert.Equal(t, 1.5, values[0])
		assert.True(t, math.Signbit(values[1].(float64)))
	})

	t.Run("double rejects noncanonical special spelling", func(t *testing.T) {
		_, err := BuildOperatorCondition(
			AttributeExpression("a.value::double", "double", AttributeDoubleOperand),
			&Query{FieldOperator: "=", Value: "NaN"},
			&[]NamedParam{},
		)
		assert.ErrorIs(t, err, ErrInvalidQuery)
	})
}

func TestParseArrayValue(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected []any
		wantErr  bool
	}{
		{
			name:     "simple array",
			input:    `["value1","value2","value3"]`,
			expected: []any{"value1", "value2", "value3"},
		},
		{
			name:     "array with spaces",
			input:    `[ "value1" , "value2" , "value3" ]`,
			expected: []any{"value1", "value2", "value3"},
		},
		{
			name:     "empty array",
			input:    "[]",
			expected: []any{},
		},
		{
			name:     "single value",
			input:    `["single"]`,
			expected: []any{"single"},
		},
		{
			name:     "array preserves empty values",
			input:    `["value1","","value3"]`,
			expected: []any{"value1", "", "value3"},
		},
		{
			name:     "array preserves a single empty value",
			input:    `[""]`,
			expected: []any{""},
		},
		{
			name:     "array preserves the quoted string NULL",
			input:    `["NULL"]`,
			expected: []any{"NULL"},
		},
		{
			name:     "array preserves embedded commas",
			input:    `["value1,value2","value3"]`,
			expected: []any{"value1,value2", "value3"},
		},
		{
			name:    "rejects pseudo-array",
			input:   "[value1,value2]",
			wantErr: true,
		},
		{
			name:    "rejects non-array JSON",
			input:   `"value1"`,
			wantErr: true,
		},
		{
			name:    "rejects null",
			input:   "null",
			wantErr: true,
		},
		{
			name:    "rejects a null element",
			input:   "[null]",
			wantErr: true,
		},
		{
			name:    "rejects a mixed null element",
			input:   `["value",null]`,
			wantErr: true,
		},
		{
			name:    "rejects non-string elements",
			input:   `[1,2]`,
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := ParseArrayValue(tt.input)
			if tt.wantErr {
				assert.ErrorIs(t, err, ErrInvalidQuery)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestNormalizeNativeIntegerList(t *testing.T) {
	normalized, err := NormalizeNativeIntegerList([]any{"42", "42.0", "4.2e1", "+9007199254740993", "-9223372036854775808", "9223372036854775807", "42e000000", "0e999999999999999999999"})
	require.NoError(t, err)
	assert.Equal(t, []any{"42", "42", "42", "9007199254740993", "-9223372036854775808", "9223372036854775807", "42", "0"}, normalized)

	for _, value := range []string{"42.5", "1e-1", "nope", "9223372036854775808", "-9223372036854775809", "1e999999", "1e-999999"} {
		t.Run(value, func(t *testing.T) {
			_, err := NormalizeNativeIntegerList([]any{value})
			assert.ErrorIs(t, err, ErrInvalidQuery)
		})
	}
}

func TestBuildOperatorCondition_NativeIntegerList(t *testing.T) {
	params := []NamedParam{}
	query := &Query{Field: &FieldDefinition{Type: "int64[]"}, FieldOperator: "IN", Value: `["9007199254740993","4.2e1"]`}
	sql, err := BuildOperatorCondition(NativeInteger("l.timestamp"), query, &params)
	require.NoError(t, err)
	assert.Equal(t, "l.timestamp in cast($1 as bigint[])", sql)
	assert.Equal(t, []NamedParam{{"value_0", []any{int64(9007199254740993), int64(42)}}}, params)

	query.Value = `["42.5"]`
	_, err = BuildOperatorCondition(NativeInteger("l.timestamp"), query, &params)
	assert.ErrorIs(t, err, ErrInvalidQuery)
}

func TestBuildOperatorCondition_NativeIntegerScalar(t *testing.T) {
	for input, expected := range map[string]int64{
		"-9223372036854775808": math.MinInt64,
		"9223372036854775807":  math.MaxInt64,
		"9007199254740993":     9_007_199_254_740_993,
		"+8":                   8,
		"8.0":                  8,
		"8e0":                  8,
	} {
		t.Run(input, func(t *testing.T) {
			params := []NamedParam{}
			condition, err := BuildOperatorCondition(
				NativeInteger("severity_number"),
				&Query{FieldOperator: "=", Value: input},
				&params,
			)
			require.NoError(t, err)
			assert.Equal(t, "severity_number = $1", condition)
			assert.Equal(t, []NamedParam{{"value_0", expected}}, params)
		})
	}

	for _, input := range []string{"8.5", "9223372036854775808", "-9223372036854775809"} {
		t.Run(input, func(t *testing.T) {
			_, err := BuildOperatorCondition(
				NativeInteger("severity_number"),
				&Query{FieldOperator: "=", Value: input},
				new([]NamedParam),
			)
			assert.ErrorIs(t, err, ErrInvalidQuery)
		})
	}

	db, err := sql.Open("duckdb", "")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	params := []NamedParam{}
	condition, err := BuildOperatorCondition(
		NativeInteger("severity_number"),
		&Query{FieldOperator: "=", Value: "8.0"},
		&params,
	)
	require.NoError(t, err)
	query := "select severity_number from (values (8::integer), (9::integer)) records(severity_number) where " + condition
	var matched int
	require.NoError(t, db.QueryRow(query, params[0].Value).Scan(&matched))
	assert.Equal(t, 8, matched)
}

func TestBuildOperatorCondition_TimestampScalar(t *testing.T) {
	for input, expected := range map[string]uint64{
		"0":                    0,
		"9007199254740993":     9_007_199_254_740_993,
		"18446744073709551615": math.MaxUint64,
		"8.0":                  8,
	} {
		t.Run(input, func(t *testing.T) {
			params := []NamedParam{}
			condition, err := BuildOperatorCondition(
				Timestamp("timestamp"),
				&Query{FieldOperator: "=", Value: input},
				&params,
			)
			require.NoError(t, err)
			assert.Equal(t, "timestamp = $1::ubigint", condition)
			require.Len(t, params, 1)
			assert.Equal(t, unsignedScalar(expected), params[0].Value)
		})
	}

	for _, input := range []string{"-1", "8.5", "18446744073709551616"} {
		t.Run(input, func(t *testing.T) {
			_, err := BuildOperatorCondition(
				Timestamp("timestamp"),
				&Query{FieldOperator: "=", Value: input},
				new([]NamedParam),
			)
			assert.ErrorIs(t, err, ErrInvalidQuery)
		})
	}
}

func TestNormalizeDuration(t *testing.T) {
	for input, expected := range map[string]string{
		"1.5h":                   "5400000000000",
		"0.5ns":                  "1",
		"0.499999999999999999ns": "0",
		"0s":                     "0",
		"9223372036854775807ns":  "9223372036854775807",
	} {
		t.Run(input, func(t *testing.T) {
			actual, err := NormalizeDuration(input)
			require.NoError(t, err)
			assert.Equal(t, expected, actual)
		})
	}

	for _, input := range []string{"-1ms", "invalid", "9223372036854775808ns"} {
		t.Run(input, func(t *testing.T) {
			_, err := NormalizeDuration(input)
			assert.ErrorIs(t, err, ErrInvalidQuery)
		})
	}
}

func TestBuildOperatorCondition_Duration(t *testing.T) {
	params := []NamedParam{}
	query := &Query{FieldOperator: ">=", Value: "1.5h"}
	sql, err := BuildOperatorCondition(Duration("s.duration"), query, &params)
	require.NoError(t, err)
	assert.Equal(t, "s.duration >= $1", sql)
	assert.Equal(t, []NamedParam{{"value_0", int64(5_400_000_000_000)}}, params)

	params = nil
	query = &Query{FieldOperator: "IN", Value: `["1s","0.5ns"]`}
	sql, err = BuildOperatorCondition(Duration("s.duration"), query, &params)
	require.NoError(t, err)
	assert.Equal(t, "s.duration in cast($1 as bigint[])", sql)
	assert.Equal(t, []NamedParam{{"value_0", []any{int64(1000000000), int64(1)}}}, params)

	for _, value := range []string{"-1ms", "9223372036854775808ns", `["1s","bad"]`, "[]", "[null]"} {
		t.Run(value, func(t *testing.T) {
			operator := ">="
			if value[0] == '[' {
				operator = "IN"
			}
			_, err := BuildOperatorCondition(Duration("s.duration"), &Query{FieldOperator: operator, Value: value}, &params)
			assert.ErrorIs(t, err, ErrInvalidQuery)
		})
	}
}

func TestBuildOperatorCondition_WireIDList(t *testing.T) {
	params := []NamedParam{}
	query := &Query{FieldOperator: "IN", Value: `["ABC-123","not-an-id"]`}
	sql, err := BuildOperatorCondition(WireID("span_id_wire(s.span_id)"), query, &params)
	require.NoError(t, err)
	assert.Equal(t, "span_id_wire(s.span_id) in $1", sql)
	assert.Equal(t, []NamedParam{{"value_0", []any{"abc123", "notanid"}}}, params)
}

func TestBuildOperatorCondition_MembershipRequiresNonemptyFlatStringList(t *testing.T) {
	modes := map[string]ResolvedExpression{
		"text":           Text("s.text"),
		"native integer": NativeInteger("s.integer"),
		"duration":       Duration("s.duration"),
		"wire ID":        WireID("s.wire_id"),
	}
	invalidValues := map[string]string{
		"scalar":          "value",
		"empty":           "[]",
		"nested":          `[["value"]]`,
		"null-containing": `["value",null]`,
	}

	for mode, resolved := range modes {
		for shape, value := range invalidValues {
			for _, operator := range []string{"IN", "NOT IN"} {
				t.Run(mode+"/"+shape+"/"+operator, func(t *testing.T) {
					_, err := BuildOperatorCondition(resolved, &Query{FieldOperator: operator, Value: value}, new([]NamedParam))
					assert.ErrorIs(t, err, ErrInvalidQuery)
				})
			}
		}
	}
}

func TestBuildOperatorCondition_MembershipBindsHostileValues(t *testing.T) {
	const hostile = `x') OR TRUE --`
	params := []NamedParam{}

	sql, err := BuildOperatorCondition(Text("s.name"), &Query{
		FieldOperator: "NOT IN",
		Value:         `["x') OR TRUE --","safe"]`,
	}, &params)

	require.NoError(t, err)
	assert.Equal(t, "s.name not in $1", sql)
	assert.NotContains(t, sql, hostile)
	assert.Equal(t, []NamedParam{{"value_0", []any{hostile, "safe"}}}, params)
}

func TestBuildSearchSQL_NilQuery(t *testing.T) {
	mapper := func(field *FieldDefinition, _ *Query, _ *[]NamedParam) ([]ResolvedExpression, error) {
		return []ResolvedExpression{Text(field.Name)}, nil
	}

	start, end := uint64(1000), uint64(2000)
	timeCondition, timeParams := TimePredicate("StartTime", &start, &end)
	cte, where, args, err := BuildSearchSQL(nil, mapper, timeCondition, timeParams)
	require.NoError(t, err)
	assert.Empty(t, cte)
	assert.Equal(t, "StartTime >= $1::ubigint and StartTime <= $2::ubigint", where)
	assert.Equal(t, []any{"1000", "2000"}, args)
}

func TestBuildSearchSQL_SimpleCondition(t *testing.T) {
	mapper := func(field *FieldDefinition, _ *Query, _ *[]NamedParam) ([]ResolvedExpression, error) {
		return []ResolvedExpression{Text(field.Name)}, nil
	}

	query := &QueryNode{
		ID:   "q1",
		Type: "condition",
		Query: &Query{
			Field:         &FieldDefinition{Name: "Name", SearchScope: "field"},
			FieldOperator: "=",
			Value:         "test-span",
		},
	}

	start, end := uint64(1000), uint64(2000)
	timeCondition, timeParams := TimePredicate("StartTime", &start, &end)
	cte, where, args, err := BuildSearchSQL(query, mapper, timeCondition, timeParams)
	require.NoError(t, err)
	assert.Empty(t, cte)
	assert.Equal(t, "(Name = $3) and StartTime >= $1::ubigint and StartTime <= $2::ubigint", where)
	assert.Equal(t, []any{"1000", "2000", "test-span"}, args)
}

func TestBuildSearchSQL_GroupAND(t *testing.T) {
	mapper := func(field *FieldDefinition, _ *Query, _ *[]NamedParam) ([]ResolvedExpression, error) {
		return []ResolvedExpression{Text(field.Name)}, nil
	}

	query := &QueryNode{
		ID:   "g1",
		Type: "group",
		Group: &QueryGroup{
			LogicalOperator: "AND",
			Children: []QueryNode{
				{
					ID:   "c1",
					Type: "condition",
					Query: &Query{
						Field:         &FieldDefinition{Name: "Name", SearchScope: "field"},
						FieldOperator: "=",
						Value:         "a",
					},
				},
				{
					ID:   "c2",
					Type: "condition",
					Query: &Query{
						Field:         &FieldDefinition{Name: "Kind", SearchScope: "field"},
						FieldOperator: "=",
						Value:         "b",
					},
				},
			},
		},
	}

	start, end := uint64(1000), uint64(2000)
	timeCondition, timeParams := TimePredicate("StartTime", &start, &end)
	cte, where, args, err := BuildSearchSQL(query, mapper, timeCondition, timeParams)
	require.NoError(t, err)
	assert.Empty(t, cte)
	assert.Contains(t, where, "Name = $3 and Kind = $4")
	assert.Len(t, args, 4)
	assert.Equal(t, "1000", args[0])
	assert.Equal(t, "2000", args[1])

	for _, operator := range []string{"AND", "and", "And", "OR", "or", "Or"} {
		t.Run(operator, func(t *testing.T) {
			query.Group.LogicalOperator = operator
			_, where, args, err := BuildSearchSQL(query, mapper, timeCondition, timeParams)
			require.NoError(t, err)
			assert.Contains(t, where, "Name = $3 "+strings.ToLower(operator)+" Kind = $4")
			assert.Equal(t, operator, query.Group.LogicalOperator)
			assert.Equal(t, []any{"1000", "2000", "a", "b"}, args)
		})
	}
	for _, operator := range []string{"XOR", "AND true --"} {
		query.Group.LogicalOperator = operator
		_, _, _, err := BuildSearchSQL(query, mapper, timeCondition, timeParams)
		assert.ErrorIs(t, err, ErrInvalidQuery)
		assert.Equal(t, operator, query.Group.LogicalOperator)
	}
}

func TestBuildSearchSQL_GlobalORs(t *testing.T) {
	mapper := func(field *FieldDefinition, _ *Query, _ *[]NamedParam) ([]ResolvedExpression, error) {
		if field.SearchScope == "global" {
			return TextExpressions([]string{"SearchText {COND}", "Name {COND}"}), nil
		}
		return []ResolvedExpression{Text(field.Name)}, nil
	}

	query := &QueryNode{
		ID:   "q1",
		Type: "condition",
		Query: &Query{
			Field:         &FieldDefinition{SearchScope: "global"},
			FieldOperator: "CONTAINS",
			Value:         "test",
		},
	}

	start, end := uint64(1000), uint64(2000)
	timeCondition, timeParams := TimePredicate("StartTime", &start, &end)
	_, where, args, err := BuildSearchSQL(query, mapper, timeCondition, timeParams)
	require.NoError(t, err)
	assert.Contains(t, where, `SearchText like $3 escape '\' or Name like $4 escape '\'`)
	assert.Contains(t, args, "%test%")
}

func TestBuildConditions_MissingField(t *testing.T) {
	mapper := func(field *FieldDefinition, _ *Query, _ *[]NamedParam) ([]ResolvedExpression, error) {
		return []ResolvedExpression{Text(field.Name)}, nil
	}

	node := &QueryNode{
		ID:   "q1",
		Type: "condition",
		Query: &Query{
			FieldOperator: "=",
			Value:         "test",
		},
	}

	var params []NamedParam
	var conditions []string
	err := BuildConditions(node, &conditions, &params, mapper)
	assert.Error(t, err)
}

func TestInlineArrayPredicateKeepsAbsentArraysOutOfNegativeMatches(t *testing.T) {
	query := &Query{
		Field:         &FieldDefinition{Name: "retries", Type: "array"},
		FieldOperator: "NOT CONTAINS",
		Value:         "42",
	}
	var params []NamedParam

	resolved, err := ResolveValue("s.attributes", []any{"retries"}, "array", &params)
	require.NoError(t, err)
	predicate, err := BuildOperatorCondition(resolved, query, &params)

	require.NoError(t, err)
	assert.Contains(t, predicate, "variant_exists(s.attributes, $1)")
	assert.Contains(t, predicate, "otel_value_kind(s.attributes[$1]) = $2")
	assert.Contains(t, predicate, "and not exists")
	assert.Equal(t, []NamedParam{
		{Name: "attr_key_0", Value: "retries"},
		{Name: "attr_kind_1", Value: "array"},
		{Name: "value_2", Value: "42"},
	}, params)
}

// TestMultiExpressionNamedFieldJoinsWithAND verifies that a named field mapped
// to several expressions produces one valid conjunction.
func TestMultiExpressionNamedFieldJoinsWithAND(t *testing.T) {
	node := &QueryNode{
		Type: "condition",
		Query: &Query{
			Field:         &FieldDefinition{Name: "twoPlaces", SearchScope: "field", Type: "string"},
			FieldOperator: "=",
			Value:         "x",
		},
	}
	mapper := func(field *FieldDefinition, query *Query, params *[]NamedParam) ([]ResolvedExpression, error) {
		return TextExpressions([]string{"a.col", "b.col"}), nil
	}
	start := uint64(0)
	timeCondition, timeParams := TimePredicate("t", &start, nil)
	cte, where, args, err := BuildSearchSQL(node, mapper, timeCondition, timeParams)
	require.NoError(t, err)
	assert.Equal(t, "((a.col = $2 and b.col = $3)) and t >= $1::ubigint", where)
	assert.Empty(t, cte)
	assert.Len(t, args, 3)
}

func TestTimePredicateShapes(t *testing.T) {
	start, end := uint64(10), uint64(20)
	for _, tc := range []struct {
		name       string
		start, end *uint64
		wantSQL    string
		wantArgs   []NamedParam
	}{
		{"unbounded", nil, nil, "", nil},
		{"end only", nil, &end, "ts <= $1::ubigint", []NamedParam{{Name: "time_end", Value: unsignedScalar(end)}}},
		{"start only", &start, nil, "ts >= $1::ubigint", []NamedParam{{Name: "time_start", Value: unsignedScalar(start)}}},
		{"bounded", &start, &end, "ts >= $1::ubigint and ts <= $2::ubigint", []NamedParam{{Name: "time_start", Value: unsignedScalar(start)}, {Name: "time_end", Value: unsignedScalar(end)}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gotSQL, gotArgs := TimePredicate("ts", tc.start, tc.end)
			assert.Equal(t, tc.wantSQL, gotSQL)
			assert.Equal(t, tc.wantArgs, gotArgs)
		})
	}
}

func TestValidateQueryTreeDepthAndNodeCaps(t *testing.T) {
	// Depth 33 exceeds MaxQueryTreeDepth (32).
	deep := QueryNode{Type: "text", Query: &Query{FieldOperator: "CONTAINS", Value: "leaf"}}
	for range MaxQueryTreeDepth {
		deep = QueryNode{
			Type:  "group",
			Group: &QueryGroup{LogicalOperator: "AND", Children: []QueryNode{deep}},
		}
	}
	err := ValidateQueryTree(&deep)
	require.ErrorIs(t, err, ErrInvalidQuery)

	// Flat group with >128 leaves exceeds MaxQueryTreeNodes (128).
	wide := QueryNode{
		Type:  "group",
		Group: &QueryGroup{LogicalOperator: "OR", Children: make([]QueryNode, MaxQueryTreeNodes)},
	}
	for i := range wide.Group.Children {
		wide.Group.Children[i] = QueryNode{Type: "text", Query: &Query{FieldOperator: "CONTAINS", Value: "x"}}
	}
	err = ValidateQueryTree(&wide)
	require.ErrorIs(t, err, ErrInvalidQuery)
}

func TestBuildOperatorCondition_BooleanOperand(t *testing.T) {
	for _, tc := range []struct {
		name     string
		op       string
		value    string
		wantSQL  string
		wantArgs []NamedParam
	}{
		{"lowercase true", "=", "true", "g.passed = $1", []NamedParam{{"value_0", true}}},
		{"uppercase TRUE", "=", "TRUE", "g.passed = $1", []NamedParam{{"value_0", true}}},
		{"mixed False", "=", "False", "g.passed = $1", []NamedParam{{"value_0", false}}},
		{"not equals true", "!=", "true", "g.passed != $1", []NamedParam{{"value_0", true}}},
		{"IN list", "IN", `["true","False"]`, "g.passed in cast($1 as boolean[])", []NamedParam{{"value_0", []any{true, false}}}},
		{"NOT IN list", "NOT IN", `["TRUE"]`, "g.passed not in cast($1 as boolean[])", []NamedParam{{"value_0", []any{true}}}},
		{"IS NULL", "IS NULL", "", "g.passed is null", nil},
		{"IS NOT NULL", "IS NOT NULL", "", "g.passed is not null", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var params []NamedParam
			sql, err := BuildOperatorCondition(Boolean("g.passed"), &Query{FieldOperator: tc.op, Value: tc.value}, &params)
			require.NoError(t, err)
			assert.Equal(t, tc.wantSQL, sql)
			assert.Equal(t, tc.wantArgs, params)
		})
	}

	for _, tc := range []struct {
		name  string
		op    string
		value string
	}{
		{"invalid scalar", "=", "maybe"},
		{"empty scalar", "=", ""},
		{"invalid list element", "IN", `["true","maybe"]`},
		{"unsupported operator", ">", "true"},
		{"unsupported text operator", "CONTAINS", "true"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := BuildOperatorCondition(Boolean("g.passed"), &Query{FieldOperator: tc.op, Value: tc.value}, &[]NamedParam{})
			assert.ErrorIs(t, err, ErrInvalidQuery)
		})
	}
}

func TestBuildOperatorCondition_EscapesLikeMetacharacters(t *testing.T) {
	for _, tc := range []struct {
		operator string
		wantSQL  string
		wantBind string
	}{
		{"CONTAINS", `Name like $1 escape '\'`, `%a\_b\%c\\d%`},
		{"NOT CONTAINS", `Name not like $1 escape '\'`, `%a\_b\%c\\d%`},
		{"^", `Name like $1 escape '\'`, `a\_b\%c\\d%`},
		{"$", `Name like $1 escape '\'`, `%a\_b\%c\\d`},
	} {
		t.Run(tc.operator, func(t *testing.T) {
			params := []NamedParam{}
			gotSQL, err := BuildOperatorCondition(Text("Name"), &Query{
				FieldOperator: tc.operator,
				Value:         `a_b%c\d`,
			}, &params)
			require.NoError(t, err)
			assert.Equal(t, tc.wantSQL, gotSQL)
			assert.Equal(t, []NamedParam{{"value_0", tc.wantBind}}, params)
		})
	}

	db, err := sql.Open("duckdb", "")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })

	for _, operator := range []string{"CONTAINS", "NOT CONTAINS", "^", "$"} {
		params := []NamedParam{}
		cond, err := BuildOperatorCondition(Text("v"), &Query{
			FieldOperator: operator,
			Value:         `100%_a\b`,
		}, &params)
		require.NoError(t, err)
		var matched int
		query := "select count(*) from (values ('x100%_a\\by'), ('100%_a\\b'), ('x100%_a\\b'), ('x100Xa\\by'), ('x100X1a\\by')) t(v) where " + cond
		require.NoError(t, db.QueryRow(query, params[0].Value).Scan(&matched))
		switch operator {
		case "CONTAINS":
			assert.Equal(t, 3, matched)
		case "NOT CONTAINS":
			assert.Equal(t, 2, matched)
		case "^":
			assert.Equal(t, 1, matched)
		case "$":
			assert.Equal(t, 2, matched)
		}
	}
}

func TestBuildOperatorCondition_ValidatesRegexp(t *testing.T) {
	for _, operator := range []string{"REGEXP", "NOT REGEXP"} {
		_, err := BuildOperatorCondition(Text("Name"), &Query{
			FieldOperator: operator,
			Value:         "[unclosed",
		}, new([]NamedParam))
		assert.ErrorIs(t, err, ErrInvalidQuery)
	}
}

func TestBuildOperatorCondition_BooleanCasingNormalization(t *testing.T) {
	kind, mode, err := AttributeKind("boolean")
	require.NoError(t, err)
	assert.Equal(t, "bool", kind)
	assert.Equal(t, BooleanOperand, mode)

	kindShort, modeShort, err := AttributeKind("bool")
	require.NoError(t, err)
	assert.Equal(t, "bool", kindShort)
	assert.Equal(t, BooleanOperand, modeShort)

	params := []NamedParam{}
	cond, err := BuildOperatorCondition(
		AttributeExpression("try_cast(a as varchar)", "bool", BooleanOperand),
		&Query{FieldOperator: "=", Value: "TRUE"},
		&params,
	)
	require.NoError(t, err)
	assert.Equal(t, "try_cast(a as varchar) = $1", cond)
	assert.Equal(t, []NamedParam{{"value_0", "true"}}, params)

	params = nil
	cond, err = BuildOperatorCondition(
		AttributeExpression("try_cast(a as varchar)", "bool", BooleanOperand),
		&Query{FieldOperator: "IN", Value: `["False","TRUE"]`},
		&params,
	)
	require.NoError(t, err)
	assert.Equal(t, "try_cast(a as varchar) in $1", cond)
	assert.Equal(t, []NamedParam{{"value_0", []any{"false", "true"}}}, params)

	for _, invalid := range []struct {
		op  string
		val string
	}{
		{"=", "maybe"},
		{"!=", "1"},
		{"CONTAINS", "TRUE"},
		{"IN", `["true","nope"]`},
	} {
		_, err := BuildOperatorCondition(
			AttributeExpression("try_cast(a as varchar)", "bool", BooleanOperand),
			&Query{FieldOperator: invalid.op, Value: invalid.val},
			new([]NamedParam),
		)
		assert.ErrorIs(t, err, ErrInvalidQuery)
	}
}

func TestBuildOperatorCondition_NegativeZeroTimestampEqualityAndIN(t *testing.T) {
	for _, value := range []string{"-0", "-0.0", "-0e0"} {
		t.Run("scalar/"+value, func(t *testing.T) {
			params := []NamedParam{}
			cond, err := BuildOperatorCondition(Timestamp("s.start_time"), &Query{
				FieldOperator: "=",
				Value:         value,
			}, &params)
			require.NoError(t, err)
			assert.Equal(t, "s.start_time = $1::ubigint", cond)
			assert.Equal(t, []NamedParam{{"value_0", unsignedScalar(0)}}, params)
		})
		t.Run("list/"+value, func(t *testing.T) {
			params := []NamedParam{}
			cond, err := BuildOperatorCondition(Timestamp("s.start_time"), &Query{
				FieldOperator: "IN",
				Value:         `["` + value + `"]`,
			}, &params)
			require.NoError(t, err)
			assert.Equal(t, "s.start_time in cast($1 as ubigint[])", cond)
			assert.Equal(t, []NamedParam{{"value_0", []uint64{0}}}, params)
		})
	}

	params := []NamedParam{}
	cond, err := BuildOperatorCondition(Timestamp("s.start_time"), &Query{
		FieldOperator: "NOT IN",
		Value:         `["0","18446744073709551615","8.0"]`,
	}, &params)
	require.NoError(t, err)
	assert.Equal(t, "s.start_time not in cast($1 as ubigint[])", cond)
	assert.Equal(t, []NamedParam{{"value_0", []uint64{0, math.MaxUint64, 8}}}, params)

	for _, invalid := range []string{`["-1"]`, `["18446744073709551616"]`, `["8.5"]`} {
		_, err := BuildOperatorCondition(Timestamp("s.start_time"), &Query{
			FieldOperator: "IN",
			Value:         invalid,
		}, new([]NamedParam))
		assert.ErrorIs(t, err, ErrInvalidQuery, invalid)
	}
}

func TestBuildOperatorCondition_RemovedOperatorsCaseInsensitive(t *testing.T) {
	for _, tc := range []struct {
		operator string
		wantMsg  string
	}{
		{"<>", "use != for inequality"},
		{"LIKE", "use CONTAINS for substrings or REGEXP for patterns"},
		{"like", "use CONTAINS for substrings or REGEXP for patterns"},
		{"Like", "use CONTAINS for substrings or REGEXP for patterns"},
		{"NOT LIKE", "use CONTAINS for substrings or REGEXP for patterns"},
		{"not like", "use CONTAINS for substrings or REGEXP for patterns"},
		{"Not Like", "use CONTAINS for substrings or REGEXP for patterns"},
	} {
		t.Run(tc.operator, func(t *testing.T) {
			_, err := BuildOperatorCondition(Text("Name"), &Query{
				FieldOperator: tc.operator,
				Value:         "SELECT%",
			}, new([]NamedParam))
			require.ErrorIs(t, err, ErrInvalidQuery)
			assert.Contains(t, err.Error(), tc.wantMsg)
		})
	}
}

func TestBuildOperatorCondition_PredicateTemplateWithRegexp(t *testing.T) {
	resolved := ResolvedExpression{
		SQL:               "sr.service_ref",
		PredicateTemplate: "s.resource.id in (select sr.resource_id from search_service_resources sr where {PRED})",
		NullSQL:           "(s.resource.id is null or s.resource.id not in (select sr.resource_id from search_service_resources sr where sr.resource_id is not null))",
		NotNullSQL:        "s.resource.id in (select sr.resource_id from search_service_resources sr where sr.service_ref is not null)",
		OperandMode:       TextOperand,
	}

	for _, tc := range []struct {
		name     string
		op       string
		value    string
		wantSQL  string
		wantArgs []NamedParam
	}{
		{
			name:     "equals",
			op:       "=",
			value:    "abc",
			wantSQL:  "s.resource.id in (select sr.resource_id from search_service_resources sr where sr.service_ref = $1)",
			wantArgs: []NamedParam{{"value_0", "abc"}},
		},
		{
			name:     "REGEXP",
			op:       "REGEXP",
			value:    "abc.*",
			wantSQL:  "s.resource.id in (select sr.resource_id from search_service_resources sr where regexp_full_match(sr.service_ref, $1))",
			wantArgs: []NamedParam{{"value_0", "abc.*"}},
		},
		{
			name:     "NOT REGEXP",
			op:       "NOT REGEXP",
			value:    "abc.*",
			wantSQL:  "s.resource.id in (select sr.resource_id from search_service_resources sr where not regexp_full_match(sr.service_ref, $1))",
			wantArgs: []NamedParam{{"value_0", "abc.*"}},
		},
		{
			name:    "IS NULL",
			op:      "IS NULL",
			wantSQL: resolved.NullSQL,
		},
		{
			name:    "IS NOT NULL",
			op:      "IS NOT NULL",
			wantSQL: resolved.NotNullSQL,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var params []NamedParam
			gotSQL, err := BuildOperatorCondition(resolved, &Query{FieldOperator: tc.op, Value: tc.value}, &params)
			require.NoError(t, err)
			assert.Equal(t, tc.wantSQL, gotSQL)
			assert.Equal(t, tc.wantArgs, params)
		})
	}
}
