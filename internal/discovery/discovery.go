// Package discovery builds the read-only discovery queries shared by the CLI and UI.
package discovery

import (
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
)

type Query struct {
	StartTime *string
	EndTime   *string
	Service   string
	// ServiceName distinguishes an exact empty service name from no filter.
	ServiceName     *string
	Namespace       *string
	ServiceIdentity *string
	Sources         Sources
	// Native emits nested SQL values for Arrow datasets instead of JSON documents.
	Native bool
}

// Unfiltered reports whether q carries no time, service, or source filters.
func (q Query) Unfiltered() bool {
	return q.StartTime == nil &&
		q.EndTime == nil &&
		q.Service == "" &&
		q.ServiceName == nil &&
		q.Namespace == nil &&
		q.ServiceIdentity == nil &&
		q.Sources == (Sources{})
}

// Sources names server-owned relations that have already applied a signal query.
// Empty names use the stored signal tables.
type Sources struct {
	Spans           string
	Logs            string
	Metrics         string
	MetricResources string
}

func source(name, fallback string) string {
	if name == "" {
		return fallback
	}
	return name
}

type Location struct {
	Signal    string `json:"signal"`
	OwnerType string `json:"ownerType"`
}

func Literal(value string) string {
	// SQL source cannot contain NUL; decode the UTF-8 bytes inside DuckDB instead.
	if strings.ContainsRune(value, 0) {
		return "decode(from_hex('" + hex.EncodeToString([]byte(value)) + "'))"
	}
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}

// ServiceIdentity is the catalogue's compact typed name/namespace reference.
// resource is a server-owned SQL alias, never query input.
func ServiceIdentity(resource string) string {
	return "(select sr.service_ref from search_service_resources sr where sr.resource_id=" + resource + ".id)"
}

// ServiceIdentityExpr builds non-correlated semi-join predicates against
// search_service_resources so filters avoid correlated delim joins over wide resources.
func ServiceIdentityExpr(resourceIDExpr string) (templateSQL, targetSQL, nullSQL, notNullSQL string) {
	return resourceIDExpr + " in (select sr.resource_id from search_service_resources sr where {PRED})",
		"sr.service_ref",
		"(" + resourceIDExpr + " is null or " + resourceIDExpr + " not in (select sr.resource_id from search_service_resources sr where sr.resource_id is not null))",
		resourceIDExpr + " in (select sr.resource_id from search_service_resources sr where sr.service_ref is not null)"
}

func NormalizeServiceRef(ref string) (string, error) {
	if len(ref) == 64 {
		if _, err := hex.DecodeString(ref); err == nil {
			return strings.ToLower(ref), nil
		}
	}
	return "", fmt.Errorf("expected a 64-digit hexadecimal serviceIdentity from services")
}

func joinConditions(conds ...string) string {
	var active []string
	for _, cond := range conds {
		if cond != "" && cond != "true" {
			active = append(active, cond)
		}
	}
	if len(active) == 0 {
		return "true"
	}
	return strings.Join(active, " and ")
}

func hasServiceFilter(query Query) bool {
	return query.ServiceName != nil || query.Service != "" || query.Namespace != nil || query.ServiceIdentity != nil
}

func (b *Builder) timeWindowCondition(field string, query Query) string {
	var conds []string
	if query.StartTime != nil {
		conds = append(conds, field+" >= "+b.Bind(*query.StartTime)+"::ubigint")
	}
	if query.EndTime != nil {
		conds = append(conds, field+" <= "+b.Bind(*query.EndTime)+"::ubigint")
	}
	return joinConditions(conds...)
}

func (b *Builder) logTimeCondition(alias string, query Query) string {
	if query.StartTime == nil && query.EndTime == nil {
		return "true"
	}
	var tsConds, obsConds []string
	prefix := ""
	if query.StartTime != nil {
		bound := b.Bind(*query.StartTime) + "::ubigint"
		tsConds = append(tsConds, alias+".timestamp >= "+bound)
		obsConds = append(obsConds, alias+".observed_timestamp >= "+bound)
		prefix = "greatest(" + alias + ".timestamp, " + alias + ".observed_timestamp) >= " + bound + " and "
	}
	if query.EndTime != nil {
		bound := b.Bind(*query.EndTime) + "::ubigint"
		tsConds = append(tsConds, alias+".timestamp <= "+bound)
		obsConds = append(obsConds, alias+".observed_timestamp <= "+bound)
	}
	return prefix + "((" + alias + ".timestamp > 0 and " + strings.Join(tsConds, " and ") + ") or ((" + alias + ".timestamp is null or " + alias + ".timestamp = 0) and " + strings.Join(obsConds, " and ") + "))"
}

func (b *Builder) serviceCondition(alias string, query Query) string {
	var conds []string
	if query.ServiceName != nil {
		conds = append(conds, alias+".service_name = "+b.Bind(*query.ServiceName))
	} else if query.Service != "" {
		conds = append(conds, alias+".service_name = "+b.Bind(query.Service))
	}
	if query.Namespace != nil {
		conds = append(conds, `coalesce(otel_value_text(`+alias+`.resource.attributes['service.namespace']), '') = `+b.Bind(*query.Namespace))
	}
	if query.ServiceIdentity != nil {
		conds = append(conds, alias+".resource.id in (select sr.resource_id from search_service_resources sr where sr.service_ref = "+b.Bind(*query.ServiceIdentity)+")")
	}
	return joinConditions(conds...)
}

func (b *Builder) Predicate(query Query) string {
	return joinConditions(b.timeWindowCondition("s.time_ns", query), b.serviceCondition("s", query))
}

// Records keeps counted record identity distinct from the attribute owner.
func (b *Builder) Records(signal, ownerType string) (string, error) {
	return b.RecordsFrom(signal, ownerType, Query{})
}

// KeyRecordsFrom collapses identical metric attribute owners (by series_id,
// resource_id, scope_id, or metric_id) before Variant decoding when no
// per-record count is needed.
func (b *Builder) KeyRecordsFrom(signal, ownerType string, query Query) (string, error) {
	if signal == "metrics" && ownerType != "exemplar" {
		return b.metricOwnerRecords(ownerType, query, false)
	}
	return b.RecordsFrom(signal, ownerType, query)
}

// ValueRecordsFrom pre-aggregates single-owner metric datapoint counts and
// min(d.id) representatives per series_id, resource_id, scope_id, or metric_id
// so Variant decoding runs per distinct owner rather than per datapoint row.
func (b *Builder) ValueRecordsFrom(signal, ownerType string, query Query) (string, error) {
	if signal == "metrics" && ownerType != "exemplar" {
		return b.metricOwnerRecords(ownerType, query, true)
	}
	return b.RecordsFrom(signal, ownerType, query)
}

func unsupportedOwnerError(signal, allowed, ownerType string) error {
	return fmt.Errorf("--signal %s supports --owner-type %s; got %q", signal, allowed, ownerType)
}

func validateSignalOwner(signal, ownerType string) error {
	switch signal {
	case "traces":
		if !slices.Contains([]string{"span", "event", "link", "resource", "scope"}, ownerType) {
			return unsupportedOwnerError(signal, "span, event, link, resource or scope", ownerType)
		}
	case "logs":
		if !slices.Contains([]string{"log", "resource", "scope"}, ownerType) {
			return unsupportedOwnerError(signal, "log, resource or scope", ownerType)
		}
	case "metrics":
		if !slices.Contains([]string{"datapoint", "exemplar", "metadata", "resource", "scope"}, ownerType) {
			return unsupportedOwnerError(signal, "datapoint, exemplar, metadata, resource or scope", ownerType)
		}
	default:
		return fmt.Errorf("unsupported --signal %q: use traces, logs or metrics", signal)
	}
	return nil
}

// CatalogueKeys reads unfiltered attribute keys for one (signal, ownerType)
// from search_paths and search_postings without scanning native Variant payloads.
// Context and metric metadata owners filter against live native references so
// post-delete liveness, cross-signal isolation, latest-descriptor metadata, and
// the >= 1 datapoint contract match RecordsFrom + Keys.
func (b *Builder) CatalogueKeys(query Query, location Location) (string, error) {
	if !query.Unfiltered() {
		return "", fmt.Errorf("CatalogueKeys requires an unfiltered query")
	}
	if err := validateSignalOwner(location.Signal, location.OwnerType); err != nil {
		return "", err
	}

	pathOwner, pathRoot := location.OwnerType, "attributes"
	if location.Signal == "metrics" && location.OwnerType == "metadata" {
		pathOwner, pathRoot = "metric", "metadata"
	}

	var ctes []string
	liveFilter := "p.id in (select l.path_id from search_postings l)"
	var liveRefs, ownerSignal string
	switch location.Signal + "/" + location.OwnerType {
	case "traces/resource":
		liveRefs = "select distinct 'resource:' || resource.id::varchar as ref from spans where resource.id is not null"
	case "traces/scope":
		liveRefs = "select distinct 'scope:' || scope.id::varchar as ref from spans where scope.id is not null"
	case "logs/resource":
		liveRefs = "select distinct 'resource:' || resource.id::varchar as ref from logs where resource.id is not null"
	case "logs/scope":
		liveRefs = "select distinct 'scope:' || scope.id::varchar as ref from logs where scope.id is not null"
	case "metrics/resource":
		liveRefs = "select distinct 'resource:' || resource_id::varchar as ref from metric_points where resource_id is not null"
	case "metrics/scope":
		liveRefs = "select distinct 'scope:' || r.scope_id::varchar as ref from metric_records r where r.record_id in (select distinct record_id from metric_points) and r.scope_id is not null"
	case "metrics/metadata":
		ownerSignal = "metric"
		liveRefs = "select 'metric:record:' || record_id::varchar as ref from metric_records where id in (select distinct metric_id from metric_points) qualify row_number() over(partition by id order by received_order desc) = 1"
	}
	if liveRefs != "" {
		ctes = append(ctes,
			"live_refs as materialized ("+liveRefs+")",
			"live_owners as materialized (select o.id from search_owners o join live_refs r on r.ref = o.ref where o.signal = '"+ownerSignal+"' and o.owner = '"+pathOwner+"')",
		)
		liveFilter = "p.id in (select l.path_id from search_postings l join live_owners o on o.id = l.owner_id)"
	}

	ctes = append(ctes, `keys as (
    select p.key, p.kind
    from search_paths p
    where p.is_attribute and p.owner = '`+pathOwner+`'
      and json_array_length(p.path) = 2
      and json_extract_string(p.path, '$[0]') = '`+pathRoot+`'
      and `+liveFilter+`
    group by p.key, p.kind
)`)
	return "with " + strings.Join(ctes, ", ") + `
select ` + object(query, "key", "key", "kind", "kind", "foundOn", "["+b.locationSQL(location)+"]") + ` as entry
from keys order by key, kind`, nil
}

func (b *Builder) metricOwnerRecords(ownerType string, query Query, weighted bool) (string, error) {
	if !slices.Contains([]string{"datapoint", "metadata", "resource", "scope"}, ownerType) {
		return "", unsupportedOwnerError("metrics", "datapoint, exemplar, metadata, resource or scope", ownerType)
	}
	selected := source(query.Sources.Metrics, "metrics")
	selection := "true"
	if query.Sources.Metrics != "" {
		selection = "exists (select 1 from " + selected + " m where m.id = d.metric_id)"
	}
	cte, recordTable, recordFilter := "", "metric_records", "true"
	hasService := hasServiceFilter(query)
	if hasService && (ownerType == "resource" || ownerType == "scope") {
		cte = "with eligible_metric_records as materialized (select r.record_id, r.resource_id, r.scope_id, r.resource, r.scope from metric_records r where " + b.serviceCondition("r", query) + ") "
		recordTable = "eligible_metric_records"
		recordFilter = "d.record_id in (select record_id from eligible_metric_records)"
	}
	timeCond := b.timeWindowCondition("d.timestamp", query)
	if hasService && (ownerType == "datapoint" || ownerType == "metadata") {
		recordFilter = "d.record_id in (select r.record_id from metric_records r where " + b.serviceCondition("r", query) + ")"
	}
	pointWhere := joinConditions(timeCond, selection, recordFilter)
	const weightCols = "min(d.id) as record_id, count(*)::bigint as record_weight"
	recordCols := "null::uuid as record_id, 1::bigint as record_weight"
	if weighted {
		recordCols = "g.record_id, g.record_weight"
	}

	switch ownerType {
	case "datapoint", "metadata":
		groupBy, groupCols, attrExpr, attrJoin := "d.series_id", "min(d.rowid) as sample_rowid", "p.attributes", "join metric_points p on p.rowid = g.sample_rowid"
		if weighted {
			groupCols = weightCols + ", arg_min(d.rowid, d.id) as sample_rowid"
		}
		if ownerType == "metadata" {
			groupBy, groupCols, attrExpr, attrJoin = "d.metric_id", "d.metric_id", "m.metadata", "left join "+selected+" m on m.id = g.metric_id"
			if weighted {
				groupCols = "d.metric_id, " + weightCols
			}
		}
		return "select " + recordCols + ", " + attrExpr + " as attributes from (select " + groupCols + " from metric_points d where " + pointWhere + " group by " + groupBy + ") g " + attrJoin, nil

	default:
		ownerIDCol, attrExpr := "r.resource_id", "r.resource.attributes"
		if ownerType == "scope" {
			ownerIDCol, attrExpr = "r.scope_id", "r.scope.attributes"
		}
		outerCols := recordCols + ", any_value(" + attrExpr + ") as attributes"
		groupCols := "d.record_id as envelope_id"
		if weighted {
			outerCols = "min(g.record_id) as record_id, sum(g.record_weight)::bigint as record_weight, arg_min(" + attrExpr + ", g.record_id) as attributes"
			groupCols += ", " + weightCols
		}
		return cte + "select " + outerCols + " from (select " + groupCols + " from metric_points d where " + pointWhere + " group by d.record_id) g join " + recordTable + " r on r.record_id = g.envelope_id group by " + ownerIDCol, nil
	}
}

func (b *Builder) RecordsFrom(signal, ownerType string, query Query) (string, error) {
	sources := query.Sources
	var identity, timestamp, service, from, directOwner, attributes, resource, scope, where string
	switch signal {
	case "traces":
		if !slices.Contains([]string{"span", "event", "link", "resource", "scope"}, ownerType) {
			return "", unsupportedOwnerError(signal, "span, event, link, resource or scope", ownerType)
		}
		identity, timestamp, service = "struct_pack(trace_id := s.trace_id, span_id := s.span_id)", "s.start_time", "s.service_name"
		from, directOwner, attributes, resource, scope = source(sources.Spans, "spans")+" s", "span", "s.attributes", "s.resource", "s.scope"
		switch ownerType {
		case "event":
			from += " cross join unnest(list_filter(s.events, lambda e: " + b.timeWindowCondition("e.timestamp", query) + ")) as child(e)"
			attributes, directOwner, timestamp = "e.attributes", "event", "e.timestamp"
			where = b.serviceCondition("s", query)
		case "link":
			from += " cross join unnest(s.links) as child(l)"
			attributes, directOwner = "l.attributes", "link"
			where = joinConditions(b.timeWindowCondition("s.start_time", query), b.serviceCondition("s", query))
		default:
			where = joinConditions(b.timeWindowCondition("s.start_time", query), b.serviceCondition("s", query))
		}
	case "logs":
		if !slices.Contains([]string{"log", "resource", "scope"}, ownerType) {
			return "", unsupportedOwnerError(signal, "log, resource or scope", ownerType)
		}
		identity, timestamp, service = "l.id", "coalesce(nullif(l.timestamp, 0), l.observed_timestamp)", "l.service_name"
		from, directOwner, attributes, resource, scope = source(sources.Logs, "logs")+" l", "log", "l.attributes", "l.resource", "l.scope"
		where = joinConditions(b.logTimeCondition("l", query), b.serviceCondition("l", query))
	case "metrics":
		if !slices.Contains([]string{"datapoint", "exemplar", "metadata", "resource", "scope"}, ownerType) {
			return "", unsupportedOwnerError(signal, "datapoint, exemplar, metadata, resource or scope", ownerType)
		}
		// Select logical metrics before scanning flat metric_points.
		// The selected relation owns whole-expression search semantics, so do
		// not rewrite its predicate against individual points or descriptors.
		selected := source(sources.Metrics, "metrics")
		selection := "true"
		if sources.Metrics != "" {
			selection = "exists (select 1 from " + selected + " m where m.id = d.metric_id)"
		}
		switch ownerType {
		case "exemplar":
			from = "exemplars e join metric_points d on d.id = e.metric_datapoint_id join metric_records r on r.record_id = d.record_id"
			identity, timestamp, service = "d.id", "e.timestamp", "r.service_name"
			attributes, directOwner, resource, scope = "e.attributes", "exemplar", "r.resource", "r.scope"
			where = joinConditions(b.timeWindowCondition("e.timestamp", query), selection, b.serviceCondition("r", query))
		default:
			from = "metric_points d join metric_records r on r.record_id = d.record_id"
			identity, timestamp, service = "d.id", "d.timestamp", "r.service_name"
			attributes, directOwner, resource, scope = "d.attributes", "datapoint", "r.resource", "r.scope"
			where = joinConditions(b.timeWindowCondition("d.timestamp", query), selection, b.serviceCondition("r", query))
			if ownerType == "metadata" {
				// Existing discovery exposes the latest logical descriptor's metadata,
				// not received-record metadata. Preserve that contract explicitly.
				attributes, directOwner = "(select m.metadata from "+selected+" m where m.id = d.metric_id)", "metadata"
			}
		}
	default:
		return "", fmt.Errorf("unsupported --signal %q: use traces, logs or metrics", signal)
	}
	switch ownerType {
	case directOwner:
	case "resource":
		attributes = resource + ".attributes"
	case "scope":
		attributes = scope + ".attributes"
	}
	result := "select " + identity + " as record_id, 1::bigint as record_weight, " + timestamp + " as time_ns, " + service + " as service_name, " + resource + " as resource, " + attributes + " as attributes from " + from
	if where != "" && where != "true" {
		result += " where " + where
	}
	return result, nil
}

func (b *Builder) locationSQL(location Location) string {
	return "struct_pack(signal := " + b.Bind(location.Signal) + ", ownerType := " + b.Bind(location.OwnerType) + ")"
}

// AttributeKeyRecords selects every supported location matching both optional
// filters while collapsing identical metric owners before Variant decoding.
func (b *Builder) AttributeKeyRecords(query Query, signal, ownerType string) (string, error) {
	return b.attributeLocationRecords(query, signal, ownerType, true)
}

// AttributeRecords selects every supported location matching both optional filters.
// The signal is part of record identity; several owners may refer to the same record.
func (b *Builder) AttributeRecords(query Query, signal, ownerType string) (string, error) {
	return b.attributeLocationRecords(query, signal, ownerType, false)
}

func (b *Builder) attributeLocationRecords(query Query, signal, ownerType string, keysOnly bool) (string, error) {
	var branches []string
	for _, group := range []struct {
		signal string
		owners []string
	}{
		{"traces", []string{"span", "event", "link", "resource", "scope"}},
		{"logs", []string{"log", "resource", "scope"}},
		{"metrics", []string{"datapoint", "exemplar", "metadata", "resource", "scope"}},
	} {
		if signal != "" && group.signal != signal {
			continue
		}
		for _, owner := range group.owners {
			if ownerType != "" && ownerType != owner {
				continue
			}
			var (
				records string
				err     error
			)
			switch {
			case keysOnly:
				records, err = b.KeyRecordsFrom(group.signal, owner, query)
			case ownerType != "":
				records, err = b.ValueRecordsFrom(group.signal, owner, query)
			default:
				records, err = b.RecordsFrom(group.signal, owner, query)
			}
			if err != nil {
				return "", err
			}
			id, spanID := "r.record_id", "null::ubigint"
			if group.signal == "traces" {
				id, spanID = "r.record_id.trace_id", "r.record_id.span_id"
			}
			branches = append(branches, "select struct_pack(signal := "+b.Bind(group.signal)+", id := "+id+", span_id := "+spanID+") as record_id, r.record_weight, "+
				b.locationSQL(Location{group.signal, owner})+" as location, r.attributes from ("+records+") r")
		}
	}
	if len(branches) == 0 {
		return "", fmt.Errorf("no attribute locations match --signal %q and --owner-type %q", signal, ownerType)
	}
	return strings.Join(branches, " union all "), nil
}

// object changes only the output representation, while selection and aggregation stay shared.
func object(query Query, fields ...string) string {
	parts := make([]string, 0, len(fields)/2)
	for i := 0; i < len(fields); i += 2 {
		if query.Native {
			parts = append(parts, `"`+fields[i]+`" := `+fields[i+1])
		} else {
			parts = append(parts, Literal(fields[i])+", "+fields[i+1])
		}
	}
	if query.Native {
		return "struct_pack(" + strings.Join(parts, ", ") + ")"
	}
	return "json_object(" + strings.Join(parts, ", ") + ")"
}

func (b *Builder) Keys(query Query, location Location, records string) string {
	return b.attributeKeys(query, records, b.locationSQL(location))
}

func (b *Builder) AttributeKeys(query Query, records string) string {
	return b.attributeKeys(query, records, "s.location")
}

func (b *Builder) attributeKeys(query Query, records, location string) string {
	// Keys need no record denominators. Enumerate each exact received attribute
	// context once, rather than encode the entire context as JSON per record.
	return `with scoped_records as (` + records + `), contexts as (
    select distinct ` + location + ` as loc, variant_to_parquet_variant(s.attributes)::struct(metadata blob, value blob) as parts
    from scoped_records s
), keys as (
    select a.key, otel_value_kind(attribute_native_field(c.parts, a.key)) as kind,
        list(distinct c.loc order by c.loc) as found_on
    from contexts c, unnest(variant_keys(variant_bytes_to_variant(c.parts.metadata || c.parts.value))) a(key)
    group by a.key, kind
)
select ` + object(query, "key", "key", "kind", "kind", "foundOn", "found_on") + ` as entry
from keys order by key, kind`
}

func (b *Builder) Values(query Query, location Location, records, key string) string {
	return b.attributeValues(query, records, key, b.locationSQL(location))
}

func (b *Builder) AttributeValues(query Query, records, key string) string {
	return b.attributeValues(query, records, key, "s.location")
}

func (b *Builder) attributeValues(query Query, records, key, location string) string {
	value := "v.identity::json"
	if query.Native {
		value = "v.value"
	}
	fields := []string{"value", value, "foundOn", "v.found_on",
		"count", "v.count", "kindCount", "k.count", "denominator", "d.count",
		"relativeFrequency", "v.count::double / nullif(d.count,0)::double"}
	if query.Native {
		fields = append(fields, "identity", "v.identity")
	}
	// Encode canonical identities once per distinct received value, not once per
	// owner. Both transports retain the same grouping and record denominators.
	// Native output also preserves a deterministic representative's received bits.
	keyParam := b.Bind(key)
	return `with records as (` + records + `), received_values as materialized (
    select s.record_id, s.record_weight, ` + location + ` as loc,
        variant_to_parquet_variant(s.attributes[` + keyParam + `])::struct(metadata blob, value blob) as parts
    from records s where variant_exists(s.attributes, ` + keyParam + `)
), distinct_values as materialized (
    select distinct parts from received_values
), identified_values as materialized (
    select parts, variant_bytes_to_variant(parts.metadata || parts.value) as value,
        otel_value_json(value)::varchar as identity from distinct_values
), owned_values as materialized (
    select r.record_id, r.record_weight, r.loc, i.parts, i.value, i.identity
    from received_values r join identified_values i on r.parts is not distinct from i.parts
), value_weights as (
    select identity, sum(record_weight)::bigint as count
    from (select identity, record_id, max(record_weight) as record_weight from owned_values group by identity, record_id)
    group by identity
), value_counts as (
    select o.identity, first(o.value order by o.record_id, o.parts) as value,
        list(distinct o.loc order by o.loc) as found_on, w.count
    from owned_values o join value_weights w using (identity)
    group by o.identity, w.count
), kind_counts as (
    select kind, sum(record_weight)::bigint as count
    from (select otel_value_kind(value) as kind, record_id, max(record_weight) as record_weight from owned_values group by kind, record_id)
    group by kind
), denominator as (
    select coalesce(sum(record_weight), 0)::bigint as count
    from (select record_id, max(record_weight) as record_weight from owned_values group by record_id)
)
select ` + object(query, fields...) + ` as entry
from value_counts v join kind_counts k on k.kind=otel_value_kind(v.value) cross join denominator d
order by v.count desc, otel_value_kind(v.value), v.identity`
}

func (b *Builder) Services(query Query) string {
	return b.services(query, "", "")
}

func (b *Builder) services(query Query, resourceFilter, serviceFilter string) string {
	// Time and search eligibility precedes grouping. Compact resource IDs join
	// the ingestion-time service catalogue so reads do not decode resource attributes.
	predicate := b.timeWindowCondition("s.time_ns", query)
	logPredicate := b.logTimeCondition("s", query)
	resourceParts := `s.resource_id`
	spanResourceFilter, logResourceFilter, metricResourceFilter, serviceRefFilter := "true", "true", "true", "true"
	if resourceFilter != "" {
		spanResourceFilter = "s.resource_id in (select resource_id from " + resourceFilter + ")"
		logResourceFilter = "s.resource_id in (select resource_id from " + resourceFilter + ")"
		metricResourceFilter = "d.resource_id in (select resource_id from " + resourceFilter + ")"
	}
	if serviceFilter != "" {
		serviceRefFilter = "s.ref in (select ref from " + serviceFilter + ")"
	}
	metricBranch := ""
	if query.Sources.MetricResources != "" {
		metricBranch = `select d.resource_id, d.metric_ids, d.data_point_count, d.exemplar_count, d.last_seen
    from ` + query.Sources.MetricResources + ` d
    where ` + metricResourceFilter
	} else {
		metricPredicate := b.timeWindowCondition("d.timestamp", query)
		metricSelection := "true"
		if query.Sources.Metrics != "" {
			metricSelection = "exists (select 1 from " + query.Sources.Metrics + " m where m.id=d.metric_id)"
		}
		metricBranch = `select d.resource_id, list(distinct d.metric_id) as metric_ids,
        count(*) as data_point_count, coalesce(sum(d.exemplar_count), 0) as exemplar_count, max(d.timestamp) as last_seen
    from metric_points d
    where ` + joinConditions(metricPredicate, metricSelection, metricResourceFilter) + ` group by d.resource_id`
	}
	lastSeen := "max(c.last_seen)::varchar"
	if query.Native {
		lastSeen = "max(c.last_seen)"
	}
	name, namespace := "c.service_name", "c.service_namespace"
	if query.Native {
		name, namespace = "c.name_preview", "c.namespace_preview"
	}
	entry := object(query,
		"serviceColorKey", "case when octet_length(encode(c.service_name))>300 then 'sha256:'||sha256(c.service_name) when starts_with(c.service_name,'sha256:') or starts_with(c.service_name,'name:') then 'name:'||c.service_name else c.service_name end",
		"labelsComplete", "c.service_name=c.name_preview and c.service_namespace=c.namespace_preview",
		"serviceNamespace", namespace, "serviceName", name, "serviceIdentity", "c.service_identity",
		"serviceNameKind", "c.name_kind",
		"serviceNamespaceKind", "c.namespace_kind",
		"traceCount", "len(list_distinct(flatten(list(coalesce(c.trace_ids, []::uuid[])))))", "spanCount", "coalesce(sum(c.span_count),0)", "errorSpanCount", "coalesce(sum(c.error_span_count),0)",
		"logCount", "coalesce(sum(c.log_count),0)", "errorLogCount", "coalesce(sum(c.error_log_count),0)",
		"logSeverityCounts", object(query, "trace", "coalesce(sum(c.trace_log_count),0)", "debug", "coalesce(sum(c.debug_log_count),0)",
			"info", "coalesce(sum(c.info_log_count),0)", "warn", "coalesce(sum(c.warn_log_count),0)", "error", "coalesce(sum(c.error_severity_log_count),0)",
			"fatal", "coalesce(sum(c.fatal_log_count),0)", "other", "coalesce(sum(c.other_log_count),0)"),
		"metricCount", "len(list_distinct(flatten(list(coalesce(c.metric_ids, []::uuid[])))))", "dataPointCount", "coalesce(sum(c.data_point_count),0)", "exemplarCount", "coalesce(sum(c.exemplar_count),0)", "lastSeen", lastSeen)
	return `with resource_counts as materialized (
    select ` + resourceParts + `, list(distinct trace_id) as trace_ids, count(*) as span_count,
        count(*) filter (where status_code = 2) as error_span_count,
        max(time_ns) as last_seen
    from (select resource.id as resource_id, trace_id, start_time as time_ns, status_code from ` + source(query.Sources.Spans, "spans") + `) s
    where ` + joinConditions(predicate, spanResourceFilter) + ` group by all
    union all by name
    select ` + resourceParts + `, count(*) as log_count,
        count(*) filter (where severity_number between 17 and 24) as error_log_count,
        count(*) filter (where severity_number between 1 and 4) as trace_log_count,
        count(*) filter (where severity_number between 5 and 8) as debug_log_count,
        count(*) filter (where severity_number between 9 and 12) as info_log_count,
        count(*) filter (where severity_number between 13 and 16) as warn_log_count,
        count(*) filter (where severity_number between 17 and 20) as error_severity_log_count,
        count(*) filter (where severity_number between 21 and 24) as fatal_log_count,
        count(*) filter (where severity_number is null or severity_number not between 1 and 24) as other_log_count,
        max(time_ns) as last_seen
    from (select resource.id as resource_id, timestamp, observed_timestamp,
        coalesce(nullif(timestamp, 0), observed_timestamp) as time_ns, severity_number from ` + source(query.Sources.Logs, "logs") + `) s
    where ` + joinConditions(logPredicate, logResourceFilter) + ` group by all
    union all by name
    ` + metricBranch + `
), service_counts as (
    select c.* exclude(resource_id), s.ref as service_identity, s.name as service_name, s.namespace as service_namespace,
        s.name_kind, s.namespace_kind, s.name_preview, s.namespace_preview
    from resource_counts c join search_service_resources r using(resource_id) join search_services s on s.ref=r.service_ref
    where ` + joinConditions(b.serviceLabelPredicate(query), serviceRefFilter) + `
)
select ` + entry + ` as entry
from service_counts c
group by c.service_identity, c.service_namespace, c.service_name, c.name_kind, c.namespace_kind, c.name_preview, c.namespace_preview
order by c.service_namespace, c.service_name, c.service_identity`
}

func (b *Builder) serviceLabelPredicate(query Query) string {
	var conds []string
	if query.ServiceName != nil {
		conds = append(conds, "s.name = "+b.Bind(*query.ServiceName))
	} else if query.Service != "" {
		conds = append(conds, "s.name = "+b.Bind(query.Service))
	}
	if query.Namespace != nil {
		conds = append(conds, "s.namespace = "+b.Bind(*query.Namespace))
	}
	if query.ServiceIdentity != nil {
		conds = append(conds, "s.ref = "+b.Bind(*query.ServiceIdentity))
	}
	return joinConditions(conds...)
}

// ServiceCount is database-wide, like navigation's signal counts. It does not
// construct service summaries, sort/page them, or expand metric datapoints.
func ServiceCount() string {
	return `with resources as (
    select resource.id as resource_id from spans
    union
    select resource.id from logs
    union
    select resource_id from metric_points
) select count(distinct service_ref) from resources join search_service_resources using(resource_id)`
}
