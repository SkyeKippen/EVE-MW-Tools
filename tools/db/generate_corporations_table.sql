-- Stores the name of each corporation the users' characters are in, and the
-- names of its seven corporation hangar divisions, so stockpiles can name a
-- division. Saved by the hourly refresh; division names need the
-- Corporation divisions permission and the Director role.
--   hangar_divisions  names of divisions 1 to 7 in order; '' for a division
--                     still using its default name; empty until read
-- Safe to run more than once.
begin;
create schema if not exists lifetime_indy;
set search_path to lifetime_indy;

create table if not exists corporations (
    corporation_id bigint primary key,
    name text not null default '',
    hangar_divisions text[] not null default '{}',
    updated_at timestamptz not null default now()
);
commit;
