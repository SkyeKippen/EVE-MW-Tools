-- Tables for the Industry Calculator page. Safe to run more than once.
--   adjusted_prices       CCP's adjusted price of each type, which job costs
--                         are worked out from; saved once a day after
--                         downtime, latest only
--   industry_cost_indices each solar system's cost index per activity
--                         (manufacturing, reaction, invention, copying, ...);
--                         saved every hour, latest only
--   structure_setups      the rigs and facility tax entered by hand for a
--                         station or structure, shared by every user
--   user_structure_rigs   a user's own rigs for a structure whose real rigs
--                         ESI shows, which only that user sees
--   industry_settings     each user's hauling rates, taxes and which
--                         structure each kind of job is done in
--   industry_calculations calculations each user saved by name
begin;
create schema if not exists lifetime_indy;
set search_path to lifetime_indy;

create table if not exists adjusted_prices (
    type_id bigint primary key,
    adjusted_price double precision not null,
    price_date date not null
);

create table if not exists industry_cost_indices (
    solar_system_id bigint not null,
    activity text not null,
    cost_index double precision not null,
    updated_at timestamptz not null default now(),
    primary key (solar_system_id, activity)
);

create table if not exists structure_setups (
    location_id bigint primary key,
    rig_type_ids bigint[] not null default '{}',
    tax_percent double precision,
    updated_by bigint,
    updated_at timestamptz not null default now()
);

create table if not exists user_structure_rigs (
    user_id bigint not null references users (user_id) on delete cascade,
    location_id bigint not null,
    rig_type_ids bigint[] not null default '{}',
    updated_at timestamptz not null default now(),
    primary key (user_id, location_id)
);

create table if not exists industry_settings (
    user_id bigint primary key references users (user_id) on delete cascade,
    settings jsonb not null,
    updated_at timestamptz not null default now()
);

create table if not exists industry_calculations (
    calculation_id bigserial primary key,
    user_id bigint not null references users (user_id) on delete cascade,
    name text not null,
    plan jsonb not null,
    saved_at timestamptz not null default now(),
    unique (user_id, name)
);
commit;
