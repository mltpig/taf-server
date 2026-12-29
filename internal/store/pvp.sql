-- A player's single pointer is retained until that player acknowledges the
-- result. The two seats never need to lock each other's player records.
CREATE TABLE IF NOT EXISTS pvp_profiles (
    uid CHAR(32) CHARACTER SET ascii COLLATE ascii_bin PRIMARY KEY,
    formation JSON NOT NULL,
    room_id CHAR(32) CHARACTER SET ascii COLLATE ascii_bin NULL,
    FOREIGN KEY (uid) REFERENCES players(uid) ON DELETE CASCADE
) ENGINE=InnoDB;

-- Only a waiting room owns its short invitation code. A private, compressed
-- snapshot includes the frozen rules, seat owners and sealed orders.
CREATE TABLE IF NOT EXISTS pvp_rooms (
    id CHAR(32) CHARACTER SET ascii COLLATE ascii_bin PRIMARY KEY,
    invite_code CHAR(6) CHARACTER SET ascii COLLATE ascii_bin UNIQUE,
    rev INT UNSIGNED NOT NULL,
    deadline_ms BIGINT NOT NULL,
    snapshot MEDIUMBLOB NOT NULL
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS pvp_requests (
    uid CHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    request_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    input_hash BINARY(32) NOT NULL,
    PRIMARY KEY (uid,request_id),
    FOREIGN KEY (uid) REFERENCES players(uid) ON DELETE CASCADE
) ENGINE=InnoDB;

-- A single pending value per key, written in the same transaction as the
-- authoritative game state. A null value requests invalidation.
CREATE TABLE IF NOT EXISTS snapshot_outbox (
    cache_key VARBINARY(255) PRIMARY KEY,
    payload MEDIUMBLOB NULL,
    queued_at TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    INDEX pending(queued_at)
) ENGINE=InnoDB;

-- The drill and queue have independent lifetimes. Only a matched pair may
-- acquire real room pointers, under both players' locks in one transaction.
CREATE TABLE IF NOT EXISTS arena_drills (
    uid CHAR(32) CHARACTER SET ascii COLLATE ascii_bin PRIMARY KEY,
    id CHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    rev INT UNSIGNED NOT NULL,
    snapshot MEDIUMBLOB NOT NULL,
    FOREIGN KEY (uid) REFERENCES players(uid) ON DELETE CASCADE
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS arena_queue (
    uid CHAR(32) CHARACTER SET ascii COLLATE ascii_bin PRIMARY KEY,
    ticket CHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    started_ms BIGINT NOT NULL,
    last_ms BIGINT NOT NULL,
    deadline_ms BIGINT NOT NULL,
    online_ms INT NOT NULL,
    games INT NOT NULL,
    wins INT NOT NULL,
    rules JSON NOT NULL,
    INDEX candidates(games, deadline_ms),
    FOREIGN KEY (uid) REFERENCES players(uid) ON DELETE CASCADE
) ENGINE=InnoDB;

-- Written while holding the room lock. No foreign key back to players:
-- resolving a room must never wait for the other player's account lock.
CREATE TABLE IF NOT EXISTS arena_results (
    seq BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    uid CHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    room_id CHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    outcome TINYINT NOT NULL,
    complete BOOLEAN NOT NULL,
    UNIQUE KEY seat(uid, room_id),
    INDEX history(uid, seq)
) ENGINE=InnoDB;

-- Only a successful random pairing is rated. Invitation matches and
-- mutually agreed runbacks do not affect quick-match experience.
CREATE TABLE IF NOT EXISTS arena_rated_rooms (
    room_id CHAR(32) CHARACTER SET ascii COLLATE ascii_bin PRIMARY KEY,
    FOREIGN KEY (room_id) REFERENCES pvp_rooms(id) ON DELETE CASCADE
) ENGINE=InnoDB;
