"""Clear development accounts explicitly on a breaking game reset, never at startup."""
import argparse
import os
from pathlib import Path
import subprocess

ROOT = Path(__file__).resolve().parents[1]
COMPOSE = ("compose", "-f", str(ROOT / "compose.yaml"), "-p", "taf")
# Children first. Shared rooms, arena records, outbox and turn sessions have
# no player foreign key. Older development schemas can lack newer tables.
ACCOUNTS = """
    roster_requests roster_profiles arena_queue arena_drills arena_results
    pvp_requests pvp_profiles arena_rated_rooms pvp_rooms story_reports story_requests story_marks
    story_puzzles story_profiles jade_rematch_rewards jade_rematches jade_first_rewards
    jade_hunt_reviews jade_battles jade_requests jade_profiles turn_sessions
    gift_claims gift_requests chat_messages ranks sessions named_accounts snapshot_outbox players
""".split()


def docker(*args, stdin=None):
    return subprocess.run(["docker", *args], cwd=ROOT, input=stdin, text=True,
                          stdout=subprocess.PIPE, check=True).stdout.strip()


def container(service):
    ident = docker(*COMPOSE, "ps", "-q", service)
    label = '{{index .Config.Labels "com.docker.compose.project.working_dir"}}'
    if not ident or docker("inspect", "-f", label, ident) != str(ROOT):
        raise SystemExit("Start this checkout's local taf mysql and redis first.")
    return ident


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--apply", action="store_true", help="delete all local taf accounts")
    args = parser.parse_args()
    endpoint = docker("context", "inspect", "-f", "{{.Endpoints.docker.Host}}")
    if os.environ.get("DOCKER_HOST") or not endpoint.startswith("unix://"):
        raise SystemExit("Only local Docker socket contexts are supported.")
    mysql, redis = container("mysql"), container("redis")

    def query(sql):
        return docker("exec", "-i", mysql, "sh", "-ec",
                      'MYSQL_PWD="$MYSQL_PASSWORD" exec mysql -N -B -u "$MYSQL_USER" taf', stdin=sql)

    def cache(*args):
        return docker("exec", redis, "redis-cli", "-e", "--raw", *args)

    tables = set(query("SHOW TABLES;").splitlines())
    unknown = tables.difference(ACCOUNTS, {"gift_codes", "chat_head"})
    if unknown or not {"players", "gift_codes"}.issubset(tables):
        raise SystemExit("Review the local schema before resetting. Unknown tables: " + str(unknown))
    if cache("PING") != "PONG":
        raise SystemExit("Local Redis unavailable")
    names = [name for name in ACCOUNTS if name in tables]
    counts = " UNION ALL ".join(f"SELECT '{name}', COUNT(*) FROM {name}" for name in names + ["gift_codes"])
    print(query(counts + ";"))
    if not args.apply:
        return

    # The client rolls back the transaction on error. Abort on other DB
    # connections, and verify every account table before committing.
    sql = ["CREATE TEMPORARY TABLE reset_check(n BIGINT NOT NULL CHECK(n=0)) ENGINE=InnoDB;",
           "START TRANSACTION;",
           "INSERT INTO reset_check SELECT COUNT(*) FROM information_schema.processlist "
           "WHERE user='taf' AND id<>CONNECTION_ID();"]
    sql.extend(f"DELETE FROM {name};" for name in names)
    if "chat_head" in tables:
        sql.append("UPDATE chat_head SET last_id=0;")
    sql.extend(f"INSERT INTO reset_check SELECT COUNT(*) FROM {name};" for name in names)
    sql.append("COMMIT;")
    query("\n".join(sql))
    # Use the game's prefix exclusively, without flushing other namespaces.
    purge = """
    local cursor = '0'
    repeat
        local batch = redis.call('SCAN', cursor, 'MATCH', 'taf:*', 'COUNT', 256)
        cursor = batch[1]
        for _, key in ipairs(batch[2]) do redis.call('UNLINK', key) end
    until cursor == '0'
    return 1
    """
    if cache("EVAL", purge, "0") != "1" or cache("--scan", "--pattern", "taf:*"):
        raise SystemExit("Verify the local taf cache before restarting.")
    print("Verified empty local account tables and cache. Gift definitions retained.")


if __name__ == "__main__":
    main()
