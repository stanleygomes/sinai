#!/bin/sh
# Starts a PostgreSQL with a small invented shop, only on this machine, to
# try Sinai without a database of yours. It needs docker.
set -eu
name=sinai-demo
port=55432
if [ -z "$(docker ps -q --filter "name=^$name\$")" ]; then
  docker run -d --name $name -p 127.0.0.1:$port:5432 -e POSTGRES_PASSWORD=demo-root -e POSTGRES_DB=shop postgres:17 >/dev/null
fi
until docker exec $name psql -h 127.0.0.1 -U postgres shop -c 'select 1' >/dev/null 2>&1; do sleep 0.5; done
docker exec -i $name psql -q -v ON_ERROR_STOP=1 -h 127.0.0.1 -U postgres shop <<'SQL'
set client_min_messages = warning;
create table if not exists customers (id int primary key, name text not null, city text, since date not null);
create table if not exists orders (id int primary key, customer_id int not null references customers, total numeric(10, 2) not null, status text not null);
insert into customers values (1, 'Ana Duarte', 'Lisbon', '2024-02-11'), (2, 'Bruno Alves', 'Porto', '2024-05-30'),
  (3, 'Carla Nunes', 'Braga', '2025-01-08'), (4, 'Davi Rocha', null, '2025-09-17'), (5, 'Elisa Prado', 'Lisbon', '2026-03-02') on conflict do nothing;
insert into orders values (101, 1, 240.00, 'paid'), (102, 1, 89.90, 'paid'), (103, 2, 1250.00, 'pending'), (104, 3, 42.50, 'paid'),
  (105, 5, 310.75, 'pending'), (106, 5, 18.00, 'cancelled') on conflict do nothing;
do $$ begin
  create role reader login password 'demo-read'; create role writer login password 'demo-write';
exception when duplicate_object then null; end $$;
grant select on all tables in schema public to reader;
alter table customers owner to writer;
alter table orders owner to writer;
SQL
cat <<EOT
A shop is in localhost:$port. Register it (the passwords are demo-read and demo-write):

  sudo sinai connections add shop --url postgres://reader@localhost:$port/shop --write-user writer --env production
  sudo sinai allow $(id -un) shop approval

To end it: docker rm -f -v $name
EOT
