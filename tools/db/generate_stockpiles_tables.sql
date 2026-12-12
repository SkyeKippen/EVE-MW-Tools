-- Creates the tables behind the Stockpiles page. Each user has their own
-- stockpiles: named groups of items, or runs of blueprints, wanted at one
-- station or structure, or anywhere in one solar system.
--   place_id         the station or structure; NULL for a system-wide one
--   solar_system_id  the system of a system-wide stockpile, which counts
--                    every station and structure there; NULL otherwise
--   kind   item (quantity is units) or blueprint_runs (quantity is runs)
-- Run after generate_users_tables.sql and generate_places_table.sql.
-- Safe to run more than once.
begin;
create schema if not exists lifetime_indy;
set search_path to lifetime_indy;

create table if not exists stockpiles (
    stockpile_id bigserial primary key,
    user_id bigint not null references users (user_id) on delete cascade,
    name text not null,
    place_id bigint not null references places (location_id),
    created_by_character_id bigint not null,
    created_by_name text not null,
    created_at timestamptz not null default now()
);
create index if not exists stockpiles_user_id_idx on stockpiles (user_id);
-- added for system-wide stockpiles
alter table stockpiles alter column place_id drop not null;
alter table stockpiles add column if not exists solar_system_id bigint;
alter table stockpiles drop constraint if exists stockpiles_place_or_system;
alter table stockpiles add constraint stockpiles_place_or_system
    check ((place_id is null) <> (solar_system_id is null));

create table if not exists stockpile_items (
    stockpile_item_id bigserial primary key,
    stockpile_id bigint not null references stockpiles (stockpile_id) on delete cascade,
    type_id bigint not null,
    name text not null,
    kind text not null check (kind in ('item', 'blueprint_runs')),
    quantity bigint not null check (quantity > 0),
    unique (stockpile_id, type_id, kind)
);
commit;
