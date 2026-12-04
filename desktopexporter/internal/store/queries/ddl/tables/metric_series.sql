create or replace view metric_series as
select d.series_id as id, d.metric_id, d.attribute_key,
       first(d.attributes order by r.received_order, d.id) as attributes
from metric_points d
join metric_records r on r.record_id = d.record_id
group by d.series_id, d.metric_id, d.attribute_key;
