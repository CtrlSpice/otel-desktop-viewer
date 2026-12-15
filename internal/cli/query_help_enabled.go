//go:build evals

package cli

const (
	queryEvalsLongSuffix    = " Evals views: eval_experiments, eval_cases, eval_results, eval_grades, eval_steps (inspect with query 'describe eval_cases')."
	queryEvalsExampleSuffix = "\n  otel-desktop-viewer query 'describe eval_cases'\n" +
		`  otel-desktop-viewer query "select e.model, avg(case when g.passed then 1.0 else 0.0 end) as pass_rate from eval_experiments e join eval_cases c on c.experiment_id = e.id join eval_results r on r.experiment_id = e.id and r.case_id = c.id join eval_grades g on g.experiment_id = e.id and g.result_id = r.id and g.target_kind = 'result' where e.evaluation = 'orca-bench' and c.name not like 'flaky-%' group by e.model"`
)
