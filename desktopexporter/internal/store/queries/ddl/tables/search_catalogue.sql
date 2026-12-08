-- Derived discovery catalogue and scalar token-trigram search index.
-- Telemetry is read from its native rows with no payload reconstruction.
create sequence if not exists search_owner_ids;
create sequence if not exists search_path_ids;
create sequence if not exists search_value_ids;
create sequence if not exists search_token_ids;
create table if not exists search_owners (
    id bigint primary key default nextval('search_owner_ids'),
    ref varchar unique not null, signal varchar not null, owner varchar not null,
    root_key varchar not null, record_key varchar not null,
    parent_ref varchar, resource_ref varchar, scope_ref varchar,
    fingerprint varchar not null
);
create table if not exists search_paths (
    id bigint primary key default nextval('search_path_ids'), identity varchar unique not null,
    owner varchar not null, path json not null, kind varchar not null,
    key varchar not null, key_text varchar not null,
    attribute_scope varchar not null, is_attribute boolean not null
);
create table if not exists search_values (
    id bigint primary key default nextval('search_value_ids'), identity varchar unique not null,
    kind varchar not null, value varchar
);
create table if not exists search_postings (
    owner_id bigint not null, path_id bigint not null, value_id bigint not null
);
create table if not exists search_tokens (
    id bigint not null default nextval('search_token_ids'),
    token_hash ubigint not null,
    token_len uinteger not null,
    sig0 ubigint not null,
    sig1 ubigint not null,
    sig2 ubigint not null,
    sig3 ubigint not null,
    token varchar not null
);
-- signal: 0 = shared context (resource/scope), 1 = span, 2 = log, 3 = metric, 4 = experiment
create table if not exists search_token_postings (
    signal utinyint not null,
    owner_kind utinyint not null,
    owner_id bigint not null,
    token_id bigint not null
);
create table if not exists search_services (
    ref varchar primary key,
    name varchar not null, namespace varchar not null,
    name_kind varchar not null, namespace_kind varchar not null,
    name_preview varchar not null, namespace_preview varchar not null
);
create table if not exists search_service_resources (
    resource_id uuid primary key, service_ref varchar not null
);
