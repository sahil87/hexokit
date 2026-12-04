#!/usr/bin/env bash
set -euo pipefail

# Exercise the installed, unmodified CLI and its fixed sudo rule in a disposable
# Linux container. Requires Docker, just and the Go toolchain.
repo=$(cd "$(dirname "$0")/.." && pwd)
temp=$(mktemp -d)
trap 'rm -rf -- "$temp"' EXIT
(cd "$repo" && just _ensure-tmux-conf)
arch=$(docker version --format '{{.Server.Arch}}')
(cd "$repo/app/backend" && CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -o "$temp/rk" ./cmd/rk)

docker run --rm -i --hostname dispatch-host \
  --mount "type=bind,src=$temp/rk,dst=/usr/local/bin/rk,readonly" \
  python:3.14-slim sh -eu <<'RIG'
apt-get update -qq
DEBIAN_FRONTEND=noninteractive apt-get install -qq -y --no-install-recommends sudo tmux >/dev/null
useradd -u 2100 -s /usr/sbin/nologin coord-store
useradd -m -u 2101 owner
useradd -u 2102 deputy
useradd -u 2103 builder
install -d -m 0755 /etc/hexokit /srv/project/.git
install -d -o coord-store -m 0700 /var/lib/coord-store/hexokit/coordinator
for stream in grants assignments; do
  install -o coord-store -m 0600 /dev/null "/var/lib/coord-store/hexokit/coordinator/$stream.jsonl"
done
cat >/etc/hexokit/coordinator.json <<'JSON'
{"host":"dispatch-host","machine":"desk","server":"work","repo":"/srv/project","state_home":"/var/lib/coord-store/hexokit","service_uid":2100,"owner_uid":2101,"deputy_uid":2102,"worker_uids":{"builder":2103},"isolated_principals":true}
JSON
cat >/srv/project/coordinator.yaml <<'YAML'
features: {deputy: true}
machines: {desk: {reach: local, always_on: true}}
workers: [{name: builder, machine: desk, target: work, agent: harness, role: builder}]
YAML
echo 'owner,deputy,builder ALL=(coord-store) NOPASSWD: NOSETENV: /usr/local/bin/rk coordinator act' >/etc/sudoers.d/coordinator
chmod 0440 /etc/sudoers.d/coordinator
visudo -cf /etc/sudoers.d/coordinator >/dev/null

python3 - <<'PY'
from datetime import datetime, timedelta, timezone
from pathlib import Path
import json
import subprocess

def request(caller, verb, body, refusal=None):
    cmd = ["runuser", "-u", caller, "--", "sudo", "-n", "-u", "coord-store",
           "/usr/local/bin/rk", "coordinator", "act"]
    response = subprocess.run(cmd, input=json.dumps({"verb": verb, "body": body}),
                              text=True, capture_output=True)
    if refusal:
        assert response.returncode != 0 and refusal in (response.stderr + response.stdout), (caller, verb, response.stderr)
        return
    assert response.returncode == 0, (caller, verb, response.stderr)
    envelope = json.loads(response.stdout)
    assert envelope["ok"], (caller, verb)
    return envelope["result"]

def owner_cron(*args):
    cmd = ["runuser", "-u", "owner", "--", "/usr/local/bin/rk", "cron", *args, "-L", "work", "--json"]
    return json.loads(subprocess.check_output(cmd, text=True))["result"]

receipt = owner_cron("add", "Check the coordinator shift status and hand back if due. This reminder grants no authority.",
                     "--name", "coordinator shift shift-a", "--role", "coordinator", "--cron", "0 11 1 1 *",
                     "--catch-up", "once", "--deliver", "skip-if-busy", "--if-absent", "skip")
assert [entry["id"] for entry in owner_cron("list")] == [receipt["id"]]
assert owner_cron("rm", receipt["id"])["removed"]
assert owner_cron("list") == []
print("PASS: ordinary coordinator account can add, inspect and remove its deadline reminder.")

for caller in ("owner", "deputy", "builder"):
    status = request(caller, "status", {})
    assert ("grants" in status) == (caller == "owner")
    assert status["queue_order"] == []

expiry = (datetime.now(timezone.utc) + timedelta(minutes=30)).strftime("%Y-%m-%dT%H:%M:%SZ")
grant = dict(id="grant-a", actor="deputy", action="assign", repo="/srv/project",
             destination="builder", revision_rule="1"*40, task="task-a",
             limits={"max_assignments": 1}, expires_at=expiry)
request("deputy", "grant", grant, "not authorized")
request("builder", "grant", grant, "not authorized")
if status["dispatcher"] == "parked":
    assert "clock" in status["parked"]
    request("owner", "grant", grant, "clock")
    streams = Path("/var/lib/coord-store/hexokit/coordinator")
    assert all((streams / (name + ".jsonl")).stat().st_size == 0 for name in ("grants", "assignments"))
    print("PASS: isolated caller access and unsynchronized-clock refusal. Positive clock path requires a synchronized Linux host.")
else:
    request("owner", "grant", grant)
    shift = dict(id="shift-a", grant_id="grant-a", generation=1, expires_at=expiry)
    request("owner", "handoff", shift)
    op = dict(id="op-a", task="task-a", attempt=1, grant_id="grant-a", generation=2,
              repo="/srv/project", destination="builder", revision="1"*40)
    request("deputy", "assign", op)
    assert request("builder", "status", {})["queue_order"] == ["op-a"]
    assert request("builder", "ack", op)["acknowledged"]
    request("deputy", "handback", dict(id="shift-a", generation=2))
    request("deputy", "assign", op, "generation")
    print("PASS: isolated grant, handoff, private delivery, acknowledgment and fenced handback on a synchronized clock.")
PY
RIG
