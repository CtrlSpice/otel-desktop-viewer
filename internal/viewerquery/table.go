package viewerquery

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/rivo/uniseg"
)

// QueryColumn describes one column returned by the viewer query RPC.
type QueryColumn struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// QueryResult holds a decoded tabular query response.
type QueryResult struct {
	Columns   []QueryColumn `json:"columns"`
	Rows      [][]any       `json:"rows"`
	Truncated bool          `json:"truncated"`
}

// TableOptions controls table truncation, byte caps, and empty-state rendering.
type TableOptions struct {
	EmptyColumnsText    string
	EmptyRowsText       string
	CellMaxBytes        int
	MaxBytes            int
	TruncatedFooter     func(shown int) string
	ByteCappedFooter    func(shown, total, maxBytes int) string
	TrimTrailingNewline bool
}

// DecodeQueryResult strictly decodes a JSON query RPC result, preserving numeric precision.
func DecodeQueryResult(raw json.RawMessage) (QueryResult, error) {
	var fields map[string]json.RawMessage
	if err := DecodeExactJSON(raw, &fields); err != nil {
		return QueryResult{}, err
	}
	if fields == nil {
		return QueryResult{}, errors.New("result must be an object")
	}

	columnsRaw, ok := fields["columns"]
	if !ok {
		return QueryResult{}, errors.New("missing columns")
	}
	if IsJSONNull(columnsRaw) {
		return QueryResult{}, errors.New("columns must be an array")
	}
	var columnValues []json.RawMessage
	if err := DecodeExactJSON(columnsRaw, &columnValues); err != nil {
		return QueryResult{}, fmt.Errorf("decode columns: %w", err)
	}
	columns := make([]QueryColumn, len(columnValues))
	for i, rawColumn := range columnValues {
		var columnFields map[string]json.RawMessage
		if err := DecodeExactJSON(rawColumn, &columnFields); err != nil || columnFields == nil {
			return QueryResult{}, fmt.Errorf("decode columns[%d]: must be an object", i)
		}
		name, nameOK := columnFields["name"]
		columnType, typeOK := columnFields["type"]
		if !nameOK || !typeOK {
			return QueryResult{}, fmt.Errorf("decode columns[%d]: missing name or type", i)
		}
		if IsJSONNull(name) || IsJSONNull(columnType) {
			return QueryResult{}, fmt.Errorf("decode columns[%d]: name and type must be strings", i)
		}
		if err := DecodeExactJSON(name, &columns[i].Name); err != nil {
			return QueryResult{}, fmt.Errorf("decode columns[%d].name: %w", i, err)
		}
		if err := DecodeExactJSON(columnType, &columns[i].Type); err != nil {
			return QueryResult{}, fmt.Errorf("decode columns[%d].type: %w", i, err)
		}
	}

	rowsRaw, ok := fields["rows"]
	if !ok {
		return QueryResult{}, errors.New("missing rows")
	}
	if IsJSONNull(rowsRaw) {
		return QueryResult{}, errors.New("rows must be an array")
	}
	var rowValues []json.RawMessage
	if err := DecodeExactJSON(rowsRaw, &rowValues); err != nil {
		return QueryResult{}, fmt.Errorf("decode rows: %w", err)
	}
	rows := make([][]any, len(rowValues))
	for i, rawRow := range rowValues {
		if IsJSONNull(rawRow) {
			return QueryResult{}, fmt.Errorf("decode rows[%d]: must be an array", i)
		}
		if err := DecodeExactJSON(rawRow, &rows[i]); err != nil {
			return QueryResult{}, fmt.Errorf("decode rows[%d]: %w", i, err)
		}
		if len(rows[i]) != len(columns) {
			return QueryResult{}, fmt.Errorf("decode rows[%d]: got %d values for %d columns", i, len(rows[i]), len(columns))
		}
	}

	truncatedRaw, ok := fields["truncated"]
	if !ok {
		return QueryResult{}, errors.New("missing truncated")
	}
	if IsJSONNull(truncatedRaw) {
		return QueryResult{}, errors.New("truncated must be a boolean")
	}
	var truncated bool
	if err := DecodeExactJSON(truncatedRaw, &truncated); err != nil {
		return QueryResult{}, fmt.Errorf("decode truncated: %w", err)
	}

	return QueryResult{Columns: columns, Rows: rows, Truncated: truncated}, nil
}

// IsJSONNull reports whether raw JSON trims to the literal null token.
func IsJSONNull(raw json.RawMessage) bool {
	return bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}

// NewExactJSONDecoder returns a JSON decoder configured with UseNumber so
// numbers retain their exact wire representation.
func NewExactJSONDecoder(r io.Reader) *json.Decoder {
	decoder := json.NewDecoder(r)
	decoder.UseNumber()
	return decoder
}

// DecodeExactJSONReader decodes a single JSON value from r while keeping
// numbers as json.Number and rejecting trailing tokens or trailing data.
func DecodeExactJSONReader(r io.Reader, target any) error {
	decoder := NewExactJSONDecoder(r)
	if err := decoder.Decode(target); err != nil {
		return err
	}
	if _, err := decoder.Token(); err != io.EOF {
		if err == nil {
			return errors.New("additional JSON value")
		}
		return fmt.Errorf("trailing data: %w", err)
	}
	return nil
}

// DecodeExactJSON decodes a single JSON value while keeping numbers as
// json.Number and rejecting trailing tokens or trailing data.
func DecodeExactJSON(raw json.RawMessage, target any) error {
	return DecodeExactJSONReader(bytes.NewReader(raw), target)
}

// FormatQueryValue converts a cell value into its display string.
func FormatQueryValue(value any) string {
	switch value := value.(type) {
	case string:
		return value
	case bool:
		return strconv.FormatBool(value)
	case json.Number:
		return value.String()
	default:
		encoded, err := json.Marshal(value)
		if err != nil {
			return fmt.Sprint(value)
		}
		return string(encoded)
	}
}

// EscapeQueryDisplay escapes control characters for single-line table output.
func EscapeQueryDisplay(value string) string {
	var escaped strings.Builder
	for _, r := range value {
		switch r {
		case '\n':
			escaped.WriteString(`\n`)
		case '\r':
			escaped.WriteString(`\r`)
		case '\t':
			escaped.WriteString(`\t`)
		case '\x1b':
			escaped.WriteString(`\u001b`)
		default:
			if unicode.IsControl(r) {
				fmt.Fprintf(&escaped, `\u%04x`, r)
			} else {
				escaped.WriteRune(r)
			}
		}
	}
	return escaped.String()
}

// TruncateUTF8Bytes truncates s on a UTF-8 rune boundary and appends a marker.
func TruncateUTF8Bytes(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "...[truncated]"
}

// FormatTable renders result as an aligned plain-text table according to opts.
func FormatTable(result QueryResult, opts TableOptions) string {
	if len(result.Columns) == 0 {
		return opts.EmptyColumnsText
	}

	widths := make([]int, len(result.Columns))
	headers := make([]string, len(result.Columns))
	for i, column := range result.Columns {
		headers[i] = EscapeQueryDisplay(column.Name)
		widths[i] = uniseg.StringWidth(headers[i])
	}

	rows := make([][]string, len(result.Rows))
	for rowIndex, row := range result.Rows {
		rows[rowIndex] = make([]string, len(result.Columns))
		for columnIndex := range result.Columns {
			value := "NULL"
			if columnIndex < len(row) && row[columnIndex] != nil {
				value = FormatQueryValue(row[columnIndex])
			}
			if opts.CellMaxBytes > 0 {
				value = TruncateUTF8Bytes(value, opts.CellMaxBytes)
			}
			value = EscapeQueryDisplay(value)
			rows[rowIndex][columnIndex] = value
			widths[columnIndex] = max(widths[columnIndex], uniseg.StringWidth(value))
		}
	}

	formatLine := func(values []string) string {
		var line strings.Builder
		for i, value := range values {
			if i > 0 {
				line.WriteString("  ")
			}
			line.WriteString(value)
			line.WriteString(strings.Repeat(" ", widths[i]-uniseg.StringWidth(value)))
		}
		line.WriteByte('\n')
		return line.String()
	}

	var output strings.Builder
	output.WriteString(formatLine(headers))
	underlines := make([]string, len(widths))
	for i, width := range widths {
		underlines[i] = strings.Repeat("-", width)
	}
	output.WriteString(formatLine(underlines))
	if len(rows) == 0 && opts.EmptyRowsText != "" {
		output.WriteString(opts.EmptyRowsText)
		return output.String()
	}
	shown := 0
	byteCapped := false
	for _, row := range rows {
		line := formatLine(row)
		if opts.MaxBytes > 0 && shown > 0 && output.Len()+len(line) > opts.MaxBytes {
			byteCapped = true
			break
		}
		output.WriteString(line)
		shown++
	}
	if byteCapped && opts.ByteCappedFooter != nil {
		output.WriteString(opts.ByteCappedFooter(shown, len(rows), opts.MaxBytes))
	} else if result.Truncated && opts.TruncatedFooter != nil {
		output.WriteString(opts.TruncatedFooter(shown))
	}
	if opts.TrimTrailingNewline {
		return strings.TrimRight(output.String(), "\n")
	}
	return output.String()
}
