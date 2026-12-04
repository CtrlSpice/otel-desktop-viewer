package nested

import (
	"context"
	"database/sql/driver"
	"strings"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/arrowingest"
	"github.com/apache/arrow-go/v18/arrow"
)

func field(n string, t arrow.DataType) arrow.Field {
	return arrow.Field{Name: n, Type: t, Nullable: true}
}

var text = arrow.BinaryTypes.String
var binaryType = arrow.BinaryTypes.Binary
var u64 = arrow.PrimitiveTypes.Uint64
var u32 = arrow.PrimitiveTypes.Uint32
var i32 = arrow.PrimitiveTypes.Int32
var i64 = arrow.PrimitiveTypes.Int64
var f64 = arrow.PrimitiveTypes.Float64

func selected(table string, names ...string) []arrow.Field {
	var out []arrow.Field
	for _, name := range names {
		for _, f := range arrowingest.TableFields(table) {
			if f.Name == name {
				out = append(out, f)
				break
			}
		}
	}
	return out
}

var eventFields = selected("events", "id", "name", "timestamp", "attributes", "dropped_attributes_count", "ordinal")
var linkFields = selected("links", "id", "linked_trace_id", "linked_span_id", "trace_state", "attributes", "dropped_attributes_count", "flags", "ordinal")

var metricPointFields = []arrow.Field{
	field("id", text),
	field("record_id", text),
	field("point_ordinal", u32),
	field("metric_id", text),
	field("resource_id", text),
	field("timestamp", u64),
	field("start_time", u64),
	field("flags", u32),
	field("double_value", f64),
	field("int_value", i64),
	field("value_type", text),
	field("count", u64),
	field("sum", f64),
	field("min", f64),
	field("max", f64),
	field("bucket_counts", arrow.ListOf(u64)),
	field("explicit_bounds", arrow.ListOf(f64)),
	field("scale", i32),
	field("zero_count", u64),
	field("zero_threshold", f64),
	field("positive_bucket_offset", i32),
	field("positive_bucket_counts", arrow.ListOf(u64)),
	field("negative_bucket_offset", i32),
	field("negative_bucket_counts", arrow.ListOf(u64)),
	field("attributes", binaryType),
	field("attribute_key", text),
	field("exemplar_count", u32),
}

var metricExemplarFields = arrowingest.TableFields("exemplars")

const resourceExpr = "struct_update(resource, attributes := variant_bytes_to_variant(resource.attributes))::otel_resource"
const scopeExpr = "struct_update(scope, attributes := variant_bytes_to_variant(scope.attributes))::otel_scope"

func spanAppender(ctx context.Context, conn driver.Conn) *arrowingest.Appender {
	fields := arrowingest.TableFields("spans")
	fields = append(fields, field("events", arrow.ListOf(arrow.StructOf(eventFields...))), field("links", arrow.ListOf(arrow.StructOf(linkFields...))))
	query := `insert into spans select * replace(trace_id::uuid as trace_id,
 variant_bytes_to_variant(attributes) as attributes,` + resourceExpr + ` as resource,` + scopeExpr + ` as scope,
	list_transform(events,lambda e:struct_update(e,id:=e.id::uuid,attributes:=variant_bytes_to_variant(e.attributes))) as events,
	list_transform(links,lambda l:struct_update(l,id:=l.id::uuid,linked_trace_id:=l.linked_trace_id::uuid,attributes:=variant_bytes_to_variant(l.attributes))) as links)
 from appended_data`
	return arrowingest.NewCustomAppender(ctx, conn, fields, query)
}

func metricAppender(ctx context.Context, conn driver.Conn) *arrowingest.Appender {
	fields := arrowingest.TableFields("metrics")
	fields = append(fields, field("record_id", text))
	names := make([]string, len(fields))
	for i, f := range fields {
		names[i] = f.Name
	}
	query := `insert into metric_records(` + strings.Join(names, ",") + `) select * replace(
 id::uuid as id,resource_id::uuid as resource_id,resource_payload_id::uuid as resource_payload_id,scope_id::uuid as scope_id,
 variant_bytes_to_variant(metadata) as metadata,` + resourceExpr + ` as resource,` + scopeExpr + ` as scope,record_id::uuid as record_id)
 from appended_data`
	return arrowingest.NewCustomAppender(ctx, conn, fields, query)
}

func pointAppender(ctx context.Context, conn driver.Conn) *arrowingest.Appender {
	query := `insert into metric_points (
		id, record_id, point_ordinal, metric_id, resource_id, series_id,
		timestamp, start_time, flags, double_value, int_value, value_type,
		count, sum, min, max, bucket_counts, explicit_bounds,
		scale, zero_count, zero_threshold,
		positive_bucket_offset, positive_bucket_counts,
		negative_bucket_offset, negative_bucket_counts,
		attributes, attribute_key, exemplar_count
	) select
		id::uuid, record_id::uuid, point_ordinal, metric_id::uuid, resource_id::uuid,
		md5(metric_id::uuid::varchar || ':' || attribute_key)::uuid,
		timestamp, start_time, flags, double_value, int_value, value_type,
		count, sum, min, max, bucket_counts, explicit_bounds,
		scale, zero_count, zero_threshold,
		positive_bucket_offset, positive_bucket_counts,
		negative_bucket_offset, negative_bucket_counts,
		variant_bytes_to_variant(attributes), attribute_key, exemplar_count
	from appended_data`
	return arrowingest.NewCustomAppender(ctx, conn, metricPointFields, query)
}

func exemplarAppender(ctx context.Context, conn driver.Conn) *arrowingest.Appender {
	query := `insert into exemplars select * replace(
		id::uuid as id,
		metric_datapoint_id::uuid as metric_datapoint_id,
		metric_id::uuid as metric_id,
		trace_id::uuid as trace_id,
		variant_bytes_to_variant(attributes) as attributes
	) from appended_data`
	return arrowingest.NewCustomAppender(ctx, conn, metricExemplarFields, query)
}
