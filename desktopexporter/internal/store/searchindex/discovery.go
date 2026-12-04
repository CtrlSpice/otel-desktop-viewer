package searchindex

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/search"
)

type DiscoveryOptions struct {
	Term   string
	Signal string
	Owner  string
	Path   []any
	Kind   string
}

type discoveryMatch struct {
	Name    string            `json:"name"`
	Scope   string            `json:"attributeScope"`
	Owner   string            `json:"owner"`
	Path    []any             `json:"path"`
	Kind    string            `json:"type"`
	Count   int64             `json:"matchCount"`
	Samples []json.RawMessage `json:"sampleValues"`
	pathID  int64
}

const signalPathOwners = `(case $1
 when '' then p.owner not in ('experiment','case','result','grade','step')
 when 'span' then p.owner in ('span','event','link','resource','scope')
 when 'log' then p.owner in ('log','resource','scope')
 when 'metric' then p.owner in ('metric','datapoint','exemplar','resource','scope')
 when 'experiment' then p.owner in ('experiment','case','result','grade','step')
 else false end)`

// Resolve shared resource/scope contexts from root telemetry owners only.
// Child rows (datapoints, exemplars, events, links) never introduce a context
// absent from their enclosing root owner, avoiding 46M+ datapoint owner scans.
func discoveryContextCTEs(signalParameter string) string {
	rootFilter := `((` + signalParameter + `='' and owner in ('span','log','metric')) or (` + signalParameter + ` in ('span','log','metric') and owner=` + signalParameter + `)) and signal<>'' and parent_ref is null`
	return `discovery_context_refs as materialized (
 select resource_ref as ref from search_owners where ` + rootFilter + ` and resource_ref is not null
 union
 select scope_ref as ref from search_owners where ` + rootFilter + ` and scope_ref is not null
), discovery_context_owners as materialized (
 select o.id from search_owners o join discovery_context_refs r using(ref) where o.signal=''
)`
}

func NormalizeSignal(signal string) (string, error) {
	switch signal {
	case "", "span", "log", "metric", "experiment":
		return signal, nil
	case "traces":
		return "span", nil
	case "logs":
		return "log", nil
	case "metrics":
		return "metric", nil
	case "evals":
		return "experiment", nil
	default:
		return "", fmt.Errorf("unknown search signal %q", signal)
	}
}

func discoveryArgs(options DiscoveryOptions) (string, []any, error) {
	signal, err := NormalizeSignal(options.Signal)
	if err != nil {
		return "", nil, err
	}
	pattern := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(options.Term) + "%"
	pathText := "null"
	if len(options.Path) > 0 {
		pathText = jsonText(options.Path)
	}
	return signal, []any{signal, options.Owner, pathText, options.Kind, pattern}, nil
}

// Discover searches names/owners first. An exact path requests values across all
// applicable owners unless Owner narrows it. Omitted Signal includes all signals.
// Compact catalogue rows are scanned, never all native attribute maps.
func Discover(ctx context.Context, db *sql.DB, options DiscoveryOptions) (json.RawMessage, error) {
	signal, args, err := discoveryArgs(options)
	if err != nil {
		return nil, err
	}
	if len(options.Path) == 0 {
		if strings.TrimSpace(options.Term) == "" {
			return json.Marshal([]discoveryMatch{})
		}
		q, _, err := unselectedDiscoverySQL(options, false)
		if err != nil {
			return nil, err
		}
		rows, err := db.QueryContext(ctx, q, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := []discoveryMatch{}
		for rows.Next() {
			m := discoveryMatch{Samples: []json.RawMessage{}}
			var path string
			if err := rows.Scan(&m.pathID, &m.Name, &m.Scope, &m.Owner, &path, &m.Kind, &m.Count); err != nil {
				return nil, err
			}
			if err := json.Unmarshal([]byte(path), &m.Path); err != nil {
				return nil, err
			}
			out = append(out, m)
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		return json.Marshal(out)
	}

	q := selectedDiscoveryCTEs() + `
 select m.id,m.key,m.attribute_scope,m.owner,m.path,m.kind,m.match_count,
  coalesce((select to_json(list(r.record order by r.ordinal))::varchar from representatives r where r.path_id=m.id),'[]')
 from matches m order by ` + discoveryOrder
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	type pendingSamples struct {
		records []string
	}
	out := []discoveryMatch{}
	var sampleLists []pendingSamples
	for rows.Next() {
		m := discoveryMatch{Samples: []json.RawMessage{}}
		var path, recordsJSON string
		if err := rows.Scan(&m.pathID, &m.Name, &m.Scope, &m.Owner, &path, &m.Kind, &m.Count, &recordsJSON); err != nil {
			rows.Close()
			return nil, err
		}
		if err := json.Unmarshal([]byte(path), &m.Path); err != nil {
			rows.Close()
			return nil, err
		}
		var records []string
		if err := json.Unmarshal([]byte(recordsJSON), &records); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, m)
		sampleLists = append(sampleLists, pendingSamples{records: records})
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	for i := range out {
		raw, err := nativeSamples(ctx, db, out[i].Owner, out[i].Path, sampleLists[i].records, signal)
		if err != nil {
			return nil, err
		}
		out[i].Samples = raw
	}
	return json.Marshal(out)
}

func unselectedDiscoverySQL(options DiscoveryOptions, allKeys bool) (string, []any, error) {
	_, args, err := discoveryArgs(options)
	if err != nil {
		return "", nil, err
	}
	if strings.TrimSpace(options.Term) == "" && !allKeys {
		return `select 0::bigint as id,''::varchar as key,''::varchar as attribute_scope,''::varchar as owner,'[]'::varchar as path,''::varchar as kind,0::bigint as match_count where false`, args[:0], nil
	}
	q := `with ` + discoveryContextCTEs("$1") + `, matched_paths as materialized (
 select p.id,p.key,p.attribute_scope,p.owner,p.path::varchar as path,p.kind
 from search_paths p
 where p.is_attribute and ` + signalPathOwners + `
   and ($2='' or p.owner=$2) and ($3='null' or p.path=$3::json) and ($4='' or p.kind=$4)
   and p.key ilike $5 escape '\'
), path_counts as (
 select p.id,p.key,p.attribute_scope,p.owner,p.path,p.kind,count(distinct l.value_id) as match_count
 from matched_paths p join search_postings l on l.path_id=p.id
 where p.owner not in ('resource','scope')
 group by p.id,p.key,p.attribute_scope,p.owner,p.path,p.kind
 union all
 select p.id,p.key,p.attribute_scope,p.owner,p.path,p.kind,count(distinct l.value_id) as match_count
 from matched_paths p join search_postings l on l.path_id=p.id join discovery_context_owners c on c.id=l.owner_id
 where p.owner in ('resource','scope')
 group by p.id,p.key,p.attribute_scope,p.owner,p.path,p.kind
)
select id,key,attribute_scope,owner,path,kind,match_count from path_counts
order by ` + discoveryOrder
	return q, args, nil
}

func selectedDiscoveryCTEs() string {
	return `with ` + discoveryContextCTEs("$1") + `, matched_paths as materialized (
 select p.id,p.key,p.attribute_scope,p.owner,p.path::varchar as path,p.kind
 from search_paths p
 where p.is_attribute and ` + signalPathOwners + `
   and ($2='' or p.owner=$2) and ($3='null' or p.path=$3::json) and ($4='' or p.kind=$4)
), matched_values as materialized (
 select v.id,v.identity,v.value
 from search_values v
 where v.value ilike $5 escape '\' or ($5='%%' and v.kind in ('map','array','empty'))
), matched_postings as materialized (
 select l.path_id,l.value_id,min(l.owner_id) as sample_owner_id
 from search_postings l join matched_paths p on p.id=l.path_id join matched_values v on v.id=l.value_id
 where p.owner not in ('resource','scope')
 group by l.path_id,l.value_id
 union all
 select l.path_id,l.value_id,min(l.owner_id) as sample_owner_id
 from search_postings l join matched_paths p on p.id=l.path_id join discovery_context_owners c on c.id=l.owner_id join matched_values v on v.id=l.value_id
 where p.owner in ('resource','scope')
 group by l.path_id,l.value_id
), matches as materialized (
 select p.id,p.key,p.attribute_scope,p.owner,p.path,p.kind,count(*) as match_count
 from matched_paths p join matched_postings mp on mp.path_id=p.id
 group by p.id,p.key,p.attribute_scope,p.owner,p.path,p.kind
), top_samples as materialized (
 select mp.path_id,mp.sample_owner_id,
  row_number() over(partition by mp.path_id order by v.value,v.identity) as ordinal
 from matched_postings mp join matched_values v on v.id=mp.value_id
 qualify ordinal<=3
), representatives as materialized (
 select ts.path_id,ts.ordinal,o.record_key as record
 from top_samples ts join search_owners o on o.id=ts.sample_owner_id
)`
}

func Definitions(ctx context.Context, db *sql.DB, signal string) (json.RawMessage, error) {
	return DefinitionsJSON(ctx, db, signal, "")
}

// Fetch the selected representatives together. Child views can expand nested
// records, so a query per representative repeats the same native payload scan.
func nativeSampleSource(owner string, path []any, signal, recordExpr string) (string, string, string, error) {
	if len(path) == 0 {
		return "", "", "", fmt.Errorf("missing selected path")
	}
	document, from := "", ""
	joinCond := "t.id=try_cast(" + recordExpr + " as uuid)"
	switch owner {
	case "span":
		from = "spans t"
		joinCond = "t.trace_id=try_cast(split_part(" + recordExpr + ",':',1) as uuid) and span_id_wire(t.span_id)=split_part(" + recordExpr + ",':',2)"
		document = "t.attributes"
	case "event":
		from = "events t"
		document = "t.attributes"
	case "link":
		from = "links t"
		document = "t.attributes"
	case "log":
		from = "logs t"
		document = "t.attributes"
		if path[0] == "body" {
			document = "t.body"
		}
	case "metric":
		from = "metric_records t"
		joinCond = "t.record_id=try_cast(" + recordExpr + " as uuid)"
		document = "t.metadata"
	case "datapoint":
		from = "metric_points t"
		document = "t.attributes"
	case "exemplar":
		from = "exemplars t"
		document = "t.attributes"
	case "experiment":
		from = "eval_experiments t"
		document = "t.metadata"
		if path[0] == "config" {
			document = "t.config"
		}
	case "case":
		from = "eval_cases t"
		joinCond = "t.experiment_id=try_cast(split_part(" + recordExpr + ",':',1) as uuid) and t.id=try_cast(split_part(" + recordExpr + ",':',2) as uuid)"
		document = "t.metadata"
		if path[0] == "input" {
			document = "t.input"
		} else if path[0] == "target" {
			document = "t.target"
		}
	case "result":
		from = "eval_results t"
		document = "t.extras"
		if path[0] == "output" {
			document = "t.output"
		}
	case "grade":
		from = "eval_grades t"
		document = "t.extras"
	case "step":
		from = "eval_steps t"
		document = "t.extras"
		if path[0] == "input" {
			document = "t.input"
		} else if path[0] == "output" {
			document = "t.output"
		}
	case "resource", "scope":
		var sources []string
		switch signal {
		case "span":
			sources = []string{"spans"}
		case "log":
			sources = []string{"logs"}
		case "metric":
			sources = []string{"metric_records"}
		default:
			sources = []string{"spans", "logs", "metric_records"}
		}
		for _, table := range sources {
			if from != "" {
				from += " union all "
			}
			from += "select " + owner + " as context from " + table
		}
		from = "(" + from + ") t"
		document = "t.context.attributes"
		joinCond = "t.context.id=try_cast(" + recordExpr + " as uuid)"
	default:
		return "", "", "", fmt.Errorf("unsupported discovery owner %q", owner)
	}
	return document, from, joinCond, nil
}

func nativeSamples(ctx context.Context, db *sql.DB, owner string, path []any, records []string, signal string) ([]json.RawMessage, error) {
	if len(records) == 0 {
		return []json.RawMessage{}, nil
	}
	document, from, joinCond, err := nativeSampleSource(owner, path, signal, "wanted.record")
	if err != nil {
		return nil, err
	}
	params := make([]search.NamedParam, len(records))
	wanted := make([]string, len(records))
	for i, record := range records {
		params[i] = search.NamedParam{Name: fmt.Sprintf("record%d", i), Value: record}
		wanted[i] = fmt.Sprintf("(%d,$%d)", i, i+1)
	}
	value, err := search.ResolveValue(document, path[1:], "", &params)
	if err != nil {
		return nil, err
	}
	args := make([]any, len(params))
	for i, p := range params {
		args[i] = p.Value
	}
	rows, err := db.QueryContext(ctx, `with representatives as (
	 select wanted.ordinal, `+value.ValueSQL+` as value from `+from+`
	 join (values `+strings.Join(wanted, ",")+`) wanted(ordinal,record) on `+joinCond+`
	 qualify row_number() over(partition by wanted.ordinal)=1
	) select otel_value_json(value)::varchar from representatives order by ordinal`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]json.RawMessage, 0, len(records))
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		out = append(out, json.RawMessage(raw))
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out) != len(records) {
		return nil, sql.ErrNoRows
	}
	return out, nil
}
