package viewerquery

import (
	"strings"
	"unicode"
)

// IsVariantJSONOrMapError reports whether a DuckDB error indicates JSON or MAP access on a VARIANT column.
func IsVariantJSONOrMapError(msg string) bool {
	if strings.Contains(msg, "Malformed JSON") {
		return true
	}
	if (strings.Contains(msg, "Function") || strings.Contains(msg, "Scalar Function") || strings.Contains(msg, "No function matches")) &&
		(strings.Contains(msg, "json_keys") || strings.Contains(msg, "json_extract") || strings.Contains(msg, "map_keys")) {
		return true
	}
	return strings.Contains(msg, "VARIANT") && (strings.Contains(msg, "UNNEST") || strings.Contains(msg, "unnest"))
}

// DuckDBDiagnosticHeader strips trailing source-line snippets from a DuckDB error message.
func DuckDBDiagnosticHeader(errMsg string) string {
	header, _, _ := strings.Cut(errMsg, "\nLINE ")
	return header
}

// HasMultipleSQLStatements reports whether statement contains a second statement after a semicolon.
func HasMultipleSQLStatements(statement string) bool {
	sawSemicolon := false
	blockCommentDepth := 0
	for i := 0; i < len(statement); i++ {
		ch := statement[i]
		if blockCommentDepth > 0 {
			if ch == '/' && i+1 < len(statement) && statement[i+1] == '*' {
				blockCommentDepth++
				i++
			} else if ch == '*' && i+1 < len(statement) && statement[i+1] == '/' {
				blockCommentDepth--
				i++
			}
			continue
		}
		if ch == '-' && i+1 < len(statement) && statement[i+1] == '-' {
			for i+1 < len(statement) && statement[i+1] != '\n' {
				i++
			}
			continue
		}
		if ch == '/' && i+1 < len(statement) && statement[i+1] == '*' {
			blockCommentDepth++
			i++
			continue
		}
		if ch == '\'' || ch == '"' {
			quote := ch
			for i++; i < len(statement); i++ {
				if statement[i] == quote {
					if i+1 < len(statement) && statement[i+1] == quote {
						i++
						continue
					}
					break
				}
			}
			if sawSemicolon {
				return true
			}
			continue
		}
		if ch == ';' {
			sawSemicolon = true
			continue
		}
		if sawSemicolon && !unicode.IsSpace(rune(ch)) {
			return true
		}
	}
	return false
}

// IsTimestampMismatchError reports whether a DuckDB error reflects a ubigint timestamp type mismatch.
func IsTimestampMismatchError(statement, msg string) bool {
	if strings.Contains(msg, "epoch_ns(") {
		return true
	}
	if strings.Contains(msg, "Epoch seconds out of range for TIMESTAMP") {
		return true
	}
	if strings.Contains(msg, "UBIGINT") &&
		(strings.Contains(msg, "TIMESTAMP") || strings.Contains(msg, "DATE") || strings.Contains(msg, "INTERVAL")) {
		return true
	}
	if strings.Contains(msg, "Conversion Error:") && strings.Contains(msg, "to UINT64") {
		return MentionsTimestampColumn(statement) || ContainsTimestampLiteral(msg)
	}
	return false
}

// MentionsTimestampColumn reports whether statement references a known nanosecond timestamp column.
func MentionsTimestampColumn(statement string) bool {
	lower := strings.ToLower(statement)
	for _, col := range []string{"start_time", "end_time", "timestamp", "observed_timestamp"} {
		if strings.Contains(lower, col) {
			return true
		}
	}
	return false
}

// ContainsTimestampLiteral reports whether msg quotes an ISO date conversion literal.
func ContainsTimestampLiteral(msg string) bool {
	const prefix = "Could not convert string '"
	_, rest, ok := strings.Cut(msg, prefix)
	if !ok {
		return false
	}
	literal, _, ok := strings.Cut(rest, "'")
	if !ok || len(literal) < 10 {
		return false
	}
	return literal[4] == '-' && literal[7] == '-' &&
		literal[0] >= '0' && literal[0] <= '9' &&
		literal[1] >= '0' && literal[1] <= '9' &&
		literal[2] >= '0' && literal[2] <= '9' &&
		literal[3] >= '0' && literal[3] <= '9'
}
