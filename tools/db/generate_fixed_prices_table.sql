-- Stores the fixed prices set on the Admin page, for items such as Titans
-- and supercarriers that rarely have a usable Jita sell price. A fixed price
-- wins over the Jita price from effective_from on. Every change is a new row
-- dated the UTC day it was made (a second change that day replaces it), so
-- the past keeps the prices it had:
--   price     the fixed price, or null when it was removed (back to Jita)
--   note      where the price came from, e.g. "contract average Dec 2026"
--   set_by    the character who set it
-- Safe to run more than once.
begin;
create schema if not exists lifetime_indy;
set search_path to lifetime_indy;

create table if not exists fixed_prices (
    type_id bigint not null,
    effective_from date not null,
    price numeric(20,2),
    note text not null default '',
    set_at timestamptz not null default now(),
    set_by text not null default '',
    primary key (type_id, effective_from)
);
commit;
