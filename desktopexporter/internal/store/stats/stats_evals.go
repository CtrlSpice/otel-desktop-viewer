//go:build evals

package stats

func evalsStatsSQLFragment() string {
	return `
			'evals', (
				with exp_res as (
					select experiment_id,
					       count(*) as result_count,
					       count(*) filter (where (error_message is not null and trim(error_message) <> '') or lower(coalesce(status, '')) in ('error', 'errored', 'crashed', 'timeout')) as error_count,
					       min(start_time) as min_start_time
					from eval_results
					group by experiment_id
				)
				select json_object(
					'runCount',     count(e.id),
					'caseCount',    (select count(*) from eval_cases),
					'resultCount',  coalesce(sum(er.result_count), 0)::bigint,
					'errorCount',   coalesce(sum(er.error_count), 0)::bigint,
					'lastReceived', cast(max(coalesce(e.start_time, er.min_start_time, e.observed_timestamp)) as varchar)
				)
				from eval_experiments e
				left join exp_res er on er.experiment_id = e.id
			),`
}
