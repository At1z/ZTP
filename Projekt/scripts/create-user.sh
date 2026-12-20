#!/usr/bin/env bash
# Registers an account and lets the administrator give it a role (a registered account only reads).
#
#   scripts/create-user.sh <login> <password> <role>     e.g. ci-bot ci-bot-password ci
#
# Env: GATEWAY (default http://localhost:8080), ADMIN_LOGIN / ADMIN_PASSWORD (defaults as in docker-compose.yml).
# Retries until auth answers, so it can run right after `make up`. An existing login keeps its password
# and only gets the role.
set -euo pipefail

login=${1:?usage: create-user.sh <login> <password> <role>}
password=${2:?usage: create-user.sh <login> <password> <role>}
role=${3:?usage: create-user.sh <login> <password> <role>}
gateway=${GATEWAY:-http://localhost:8080}

post() { curl -sS -o /dev/null -w '%{http_code}' "$gateway$1" -H 'Content-Type: application/json' -d "$2"; }

status=000
for _ in $(seq 30); do
  status=$(post /auth/register "$(jq -n --arg l "$login" --arg p "$password" '{login: $l, password: $p}')" || true)
  [ "$status" != 000 ] && [ "$status" -lt 500 ] && break
  sleep 1
done
case $status in
  201 | 409) ;; # created, or the login exists already
  *) echo "create-user: register answered $status" >&2 && exit 1 ;;
esac

admin=$(curl -fsS "$gateway/auth/login" -H 'Content-Type: application/json' \
  -d "$(jq -n --arg l "${ADMIN_LOGIN:-admin}" --arg p "${ADMIN_PASSWORD:-admin-password}" '{login: $l, password: $p}')" |
  jq -er .access_token)
id=$(curl -fsS "$gateway/auth/users" -H "Authorization: Bearer $admin" |
  jq -er --arg l "$login" '.[] | select(.login == $l) | .id')
curl -fsS -X PUT "$gateway/auth/roles/$role/users/$id" -H "Authorization: Bearer $admin"
echo "user $login (id $id) has role $role"
