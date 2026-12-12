-- Stores the names players gave their station containers and other cargo
-- containers, so a stockpile can be narrowed to one. The hourly refresh
-- replaces an owner's names right after their assets. Containers still
-- named after their type have no row.
-- Run after generate_assets_table.sql. Safe to run more than once.
begin;
create schema if not exists lifetime_indy;
set search_path to lifetime_indy;

create table if not exists asset_names (
    owner_id bigint not null,
    item_id bigint not null,
    name text not null,
    primary key (owner_id, item_id)
);
commit;
