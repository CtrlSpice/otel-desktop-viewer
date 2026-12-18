package mcpserver

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

// ValidationError carries a crisp error message plus a targeted recovery hint
// so an agent can fix malformed IR in one turn without reading full docs.
type ValidationError struct {
	Field   string
	Message string
	Hint    string
}

func (e *ValidationError) Error() string {
	if e.Hint == "" {
		return fmt.Sprintf("%s: %s", e.Field, e.Message)
	}
	return fmt.Sprintf("%s: %s. Hint: %s", e.Field, e.Message, e.Hint)
}

const (
	rootHint           = `expected {"version": 1, "title": "...", "mode": "stack"|"tabs", "blocks": [...]}. Allowed block kinds: "trace_waterfall"`
	traceWaterfallHint = `trace_waterfall expects ref: {"traceId": "<32-hex>", "includeLogs": bool?} and optional overlay: {"focusSpanId": "<16-hex>", "highlightSpanIds": ["<16-hex>", ...], "fields": ["<field-or-attr-key>", ...]} (at most 6 fields)`
)

// DecodeAndValidateSpec strictly decodes raw JSON into an IllustrationSpec,
// rejecting unknown keys, nesting, raw styling props, and invalid IDs.
func DecodeAndValidateSpec(raw json.RawMessage) (*IllustrationSpec, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, &ValidationError{
			Field:   "spec",
			Message: "empty input",
			Hint:    rootHint,
		}
	}
	var spec IllustrationSpec
	if err := decodeStrictJSON(raw, &spec); err != nil {
		return nil, &ValidationError{
			Field:   "spec",
			Message: err.Error(),
			Hint:    rootHint,
		}
	}
	if err := validateSpec(&spec); err != nil {
		return nil, err
	}
	return &spec, nil
}

func decodeStrictJSON(raw []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			return errors.New("unexpected trailing JSON value")
		}
		return err
	}
	return nil
}

func validateSpec(spec *IllustrationSpec) error {
	if spec.Version != IRVersion {
		return &ValidationError{
			Field:   "version",
			Message: fmt.Sprintf("unsupported version %d", spec.Version),
			Hint:    `set "version": 1`,
		}
	}
	spec.Title = strings.TrimSpace(spec.Title)
	if spec.Title == "" || len(spec.Title) > MaxTitleLength {
		return &ValidationError{
			Field:   "title",
			Message: fmt.Sprintf("must be 1 to %d characters", MaxTitleLength),
			Hint:    `provide a concise figure title`,
		}
	}
	switch spec.Mode {
	case "":
		spec.Mode = ModeStack
	case ModeStack, ModeTabs:
	default:
		return &ValidationError{
			Field:   "mode",
			Message: fmt.Sprintf("unsupported mode %q", spec.Mode),
			Hint:    `use "stack" or "tabs"`,
		}
	}
	if len(spec.Blocks) == 0 || len(spec.Blocks) > MaxBlocks {
		return &ValidationError{
			Field:   "blocks",
			Message: fmt.Sprintf("must contain 1 to %d blocks (got %d)", MaxBlocks, len(spec.Blocks)),
			Hint:    rootHint,
		}
	}
	for i := range spec.Blocks {
		if err := validateBlock(i, &spec.Blocks[i]); err != nil {
			return err
		}
	}
	return nil
}

func validateBlock(index int, block *BlockSpec) error {
	prefix := fmt.Sprintf("blocks[%d]", index)
	block.Title = strings.TrimSpace(block.Title)
	if len(block.Title) > MaxTitleLength {
		return &ValidationError{
			Field:   prefix + ".title",
			Message: fmt.Sprintf("exceeds %d characters", MaxTitleLength),
		}
	}
	block.Note = strings.TrimSpace(block.Note)
	if len(block.Note) > MaxNoteLength {
		return &ValidationError{
			Field:   prefix + ".note",
			Message: fmt.Sprintf("exceeds %d characters", MaxNoteLength),
		}
	}
	if !isValidTone(block.Tone) {
		return &ValidationError{
			Field:   prefix + ".tone",
			Message: fmt.Sprintf("unsupported tone %q", block.Tone),
			Hint:    `allowed tones: "neutral", "positive", "warning", "danger", "accent"`,
		}
	}
	if len(bytes.TrimSpace(block.Ref)) == 0 || string(bytes.TrimSpace(block.Ref)) == "null" {
		return &ValidationError{
			Field:   prefix + ".ref",
			Message: "missing ref object",
			Hint:    hintForKind(block.Kind),
		}
	}

	switch block.Kind {
	case KindTraceWaterfall:
		var ref TraceWaterfallRef
		if err := decodeStrictJSON(block.Ref, &ref); err != nil {
			return &ValidationError{
				Field:   prefix + ".ref",
				Message: err.Error(),
				Hint:    traceWaterfallHint,
			}
		}
		traceID, err := normalizeHexID(ref.TraceID, 32)
		if err != nil {
			return &ValidationError{
				Field:   prefix + ".ref.traceId",
				Message: err.Error(),
				Hint:    traceWaterfallHint,
			}
		}
		ref.TraceID = traceID
		block.TraceRef = &ref

		if len(bytes.TrimSpace(block.Overlay)) > 0 && string(bytes.TrimSpace(block.Overlay)) != "null" {
			var overlay TraceWaterfallOverlay
			if err := decodeStrictJSON(block.Overlay, &overlay); err != nil {
				return &ValidationError{
					Field:   prefix + ".overlay",
					Message: err.Error(),
					Hint:    traceWaterfallHint,
				}
			}
			if strings.TrimSpace(overlay.FocusSpanID) != "" {
				focusID, err := normalizeHexID(overlay.FocusSpanID, 16)
				if err != nil {
					return &ValidationError{
						Field:   prefix + ".overlay.focusSpanId",
						Message: err.Error(),
						Hint:    traceWaterfallHint,
					}
				}
				overlay.FocusSpanID = focusID
			}
			if len(overlay.HighlightSpanIDs) > MaxHighlightSpans {
				return &ValidationError{
					Field:   prefix + ".overlay.highlightSpanIds",
					Message: fmt.Sprintf("at most %d highlightSpanIds allowed", MaxHighlightSpans),
					Hint:    traceWaterfallHint,
				}
			}
			seen := make(map[string]struct{}, len(overlay.HighlightSpanIDs))
			cleaned := make([]string, 0, len(overlay.HighlightSpanIDs))
			for j, rawID := range overlay.HighlightSpanIDs {
				id, err := normalizeHexID(rawID, 16)
				if err != nil {
					return &ValidationError{
						Field:   fmt.Sprintf("%s.overlay.highlightSpanIds[%d]", prefix, j),
						Message: err.Error(),
						Hint:    traceWaterfallHint,
					}
				}
				if _, dup := seen[id]; !dup {
					seen[id] = struct{}{}
					cleaned = append(cleaned, id)
				}
			}
			overlay.HighlightSpanIDs = cleaned
			if len(overlay.Fields) > MaxOverlayFields {
				return &ValidationError{
					Field:   prefix + ".overlay.fields",
					Message: fmt.Sprintf("at most %d fields allowed (got %d)", MaxOverlayFields, len(overlay.Fields)),
					Hint:    `pick at most 6 span or attribute keys that directly support your explanation`,
				}
			}
			seenFields := make(map[string]struct{}, len(overlay.Fields))
			cleanedFields := make([]string, 0, len(overlay.Fields))
			for j, rawField := range overlay.Fields {
				key := strings.TrimSpace(rawField)
				if key == "" || len(key) > MaxFieldNameLength {
					return &ValidationError{
						Field:   fmt.Sprintf("%s.overlay.fields[%d]", prefix, j),
						Message: fmt.Sprintf("must be a non-empty attribute or field key up to %d characters", MaxFieldNameLength),
						Hint:    traceWaterfallHint,
					}
				}
				if _, dup := seenFields[key]; !dup {
					seenFields[key] = struct{}{}
					cleanedFields = append(cleanedFields, key)
				}
			}
			overlay.Fields = cleanedFields
			block.TraceOverlay = &overlay
		}
		return nil

	default:
		return &ValidationError{
			Field:   prefix + ".kind",
			Message: fmt.Sprintf("unsupported block kind %q", block.Kind),
			Hint:    `allowed kinds: "trace_waterfall". Read resource "otel://ir-guide" for examples`,
		}
	}
}

func hintForKind(kind BlockKind) string {
	switch kind {
	case KindTraceWaterfall:
		return traceWaterfallHint
	default:
		return rootHint
	}
}

func isValidTone(t Tone) bool {
	switch t {
	case "", ToneNeutral, TonePositive, ToneWarning, ToneDanger, ToneAccent:
		return true
	default:
		return false
	}
}

func normalizeHexID(raw string, hexLen int) (string, error) {
	cleaned := strings.ToLower(strings.TrimSpace(raw))
	if hexLen == 32 {
		cleaned = strings.ReplaceAll(cleaned, "-", "")
	}
	if len(cleaned) != hexLen {
		return "", fmt.Errorf("expected %d hex characters, got %d", hexLen, len(cleaned))
	}
	if _, err := hex.DecodeString(cleaned); err != nil {
		return "", fmt.Errorf("must be valid hex: %w", err)
	}
	return cleaned, nil
}
