create table if not exists eval_tags (
    scope_kind varchar not null,
    evaluation varchar not null default '',
    scope_key varchar not null,
    tag varchar not null,
    created_at bigint not null,
    primary key (scope_kind, evaluation, scope_key, tag),
    check (scope_kind in ('experiment', 'case'))
);

create table if not exists eval_notes (
    scope_kind varchar not null,
    evaluation varchar not null default '',
    scope_key varchar not null,
    note varchar not null,
    updated_at bigint not null,
    primary key (scope_kind, evaluation, scope_key),
    check (scope_kind in ('experiment', 'case'))
);
