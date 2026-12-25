package searchindex

import (
	"context"
	"database/sql/driver"
	"io"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/arrowbridge"
	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
)

type serviceResource struct {
	resource, service string
	attributes        []byte
}

func queryMissingServiceRows(ctx context.Context, conn driver.Conn, services []serviceResource) (needService, needResource []int, queried bool, err error) {
	q, ok := conn.(driver.QueryerContext)
	if !ok {
		return nil, nil, false, nil
	}
	idxs := make([]uint32, len(services))
	resIDs := make([]string, len(services))
	svcRefs := make([]string, len(services))
	for i, r := range services {
		idxs[i] = uint32(i)
		resIDs[i] = r.resource
		svcRefs[i] = r.service
	}
	var dest [3]driver.Value
	for start := 0; start < len(services); start += tokenChunkSize {
		end := min(start+tokenChunkSize, len(services))
		args, err := arguments(conn, []any{idxs[start:end], resIDs[start:end], svcRefs[start:end]})
		if err != nil {
			return nil, nil, false, err
		}
		rows, err := q.QueryContext(ctx, `select i.idx,
  s.ref is null as need_service,
  r.resource_id is null as need_resource
 from (select unnest(?::uinteger[]) as idx, unnest(?::varchar[]) as resource_id, unnest(?::varchar[]) as service_ref) i
 left join search_services s on s.ref = i.service_ref
 left join search_service_resources r on r.resource_id = i.resource_id::uuid
 where s.ref is null or r.resource_id is null`, args)
		if err != nil {
			return nil, nil, false, err
		}
		for {
			err = rows.Next(dest[:])
			if err == io.EOF {
				break
			}
			if err != nil {
				_ = rows.Close()
				return nil, nil, false, err
			}
			var rowIdx int
			switch v := dest[0].(type) {
			case uint32:
				rowIdx = int(v)
			case int32:
				rowIdx = int(v)
			case int64:
				rowIdx = int(v)
			case uint64:
				rowIdx = int(v)
			default:
				_ = rows.Close()
				return nil, nil, false, nil
			}
			if ns, ok := dest[1].(bool); ok && ns {
				needService = append(needService, rowIdx)
			}
			if nr, ok := dest[2].(bool); ok && nr {
				needResource = append(needResource, rowIdx)
			}
		}
		if err := rows.Close(); err != nil {
			return nil, nil, false, err
		}
	}
	return needService, needResource, true, nil
}

// Service identities reuse the catalogue's typed value identities. Resource
// schema, scope, and unrelated attributes do not participate in the pair.
func (b *Batch) writeServices(ctx context.Context, conn driver.Conn) error {
	if len(b.services) == 0 {
		return nil
	}
	services := b.services
	defer func() { b.services = nil }()

	needService, needResource, queried, err := queryMissingServiceRows(ctx, conn, services)
	if err != nil {
		return err
	}
	if queried && len(needService) == 0 && len(needResource) == 0 {
		return nil
	}

	// Deduplicate candidate new services by service_ref using the smallest
	// resource_id to match distinct on(service_ref) order by service_ref, resource_id.
	var missing []serviceResource
	if !queried {
		needService = make([]int, len(services))
		needResource = make([]int, len(services))
		for i := range services {
			needService[i] = i
			needResource[i] = i
		}
	}
	if len(needService) > 0 {
		byRef := make(map[string]int, len(needService))
		distinctRefs := make([]string, 0, len(needService))
		for _, idx := range needService {
			r := services[idx]
			if prevIdx, ok := byRef[r.service]; ok {
				if r.resource < services[prevIdx].resource {
					byRef[r.service] = idx
				}
				continue
			}
			byRef[r.service] = idx
			distinctRefs = append(distinctRefs, r.service)
		}
		missing = make([]serviceResource, 0, len(distinctRefs))
		for _, ref := range distinctRefs {
			missing = append(missing, services[byRef[ref]])
		}
	}

	exec := connection{conn}
	if len(missing) > 0 {
		rows := array.NewRecordBuilder(arrowbridge.Allocator(), arrow.NewSchema([]arrow.Field{
			{Name: "resource_id", Type: arrow.BinaryTypes.String},
			{Name: "service_ref", Type: arrow.BinaryTypes.String},
			{Name: "attributes", Type: arrow.BinaryTypes.Binary},
		}, nil))
		defer rows.Release()
		rows.Reserve(len(missing))
		resCol := rows.Field(0).(*array.StringBuilder)
		refCol := rows.Field(1).(*array.StringBuilder)
		attrCol := rows.Field(2).(*array.BinaryBuilder)
		for _, r := range missing {
			resCol.Append(r.resource)
			refCol.Append(r.service)
			attrCol.Append(r.attributes)
		}
		release, err := streamRegister(ctx, conn, "stream_services", rows)
		if err != nil {
			return err
		}
		defer release()
		// Format labels only for new services. Filtering and ordering use the exact
		// labels; Arrow summaries use bounded previews. Native telemetry stays owned
		// by its received record, including the values used for exact inspection.
		if _, err = exec.ExecContext(ctx, `insert into search_services
 with fresh as materialized (
   select distinct on(service_ref) service_ref, attributes
   from stream_services i where not exists(select 1 from search_services s where s.ref=i.service_ref)
   order by service_ref, resource_id
 ), fields as materialized (
   select service_ref, variant_exists(a,'service.name') as present,
     a['service.name'] as name,
     case when variant_exists(a,'service.namespace') then a['service.namespace'] else ''::variant end as namespace
   from (select service_ref, variant_bytes_to_variant(attributes) a from fresh)
 ), decoded as materialized (
   select service_ref, present, name, namespace,
     otel_value_text(name) as name_text,
     otel_value_text(namespace) as namespace_text,
     case when present then otel_value_kind(name) else 'missing' end as name_kind,
     otel_value_kind(namespace) as namespace_kind
   from fields
 )
 select service_ref, coalesce(name_text,''), coalesce(namespace_text,''),
   name_kind, namespace_kind,
   case when not present then '' when name_kind='string' then
       case when length(name_text)>300 then left(name_text,299)||'…' else name_text end
       else native_column_preview(name) end,
   case when namespace_kind='string' then
       case when length(namespace_text)>300 then left(namespace_text,299)||'…' else namespace_text end
       else native_column_preview(namespace) end
 from decoded`); err != nil {
			return err
		}
	}

	if len(needResource) == 0 {
		return nil
	}
	resourceIDs := make([]string, len(needResource))
	serviceRefs := make([]string, len(needResource))
	for i, idx := range needResource {
		resourceIDs[i] = services[idx].resource
		serviceRefs[i] = services[idx].service
	}
	for start := 0; start < len(needResource); start += tokenChunkSize {
		end := min(start+tokenChunkSize, len(needResource))
		if _, err := exec.ExecContext(ctx, `insert into search_service_resources
 select i.resource_id::uuid, i.service_ref
 from (select unnest(?::varchar[]) as resource_id, unnest(?::varchar[]) as service_ref) i
 where not exists (select 1 from search_service_resources r where r.resource_id = i.resource_id::uuid)
 on conflict(resource_id) do nothing`,
			resourceIDs[start:end], serviceRefs[start:end]); err != nil {
			return err
		}
	}
	return nil
}
