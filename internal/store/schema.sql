CREATE TABLE IF NOT EXISTS players (
    uid CHAR(32) CHARACTER SET ascii COLLATE ascii_bin PRIMARY KEY,
    guest_hash BINARY(32) NOT NULL UNIQUE,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
) ENGINE=InnoDB;

-- Named logins are private and distinct from the guest key namespace.
-- A null uid only exists during the first login transaction.
CREATE TABLE IF NOT EXISTS named_accounts (
    account_hash BINARY(32) PRIMARY KEY,
    uid CHAR(32) CHARACTER SET ascii COLLATE ascii_bin UNIQUE,
    FOREIGN KEY (uid) REFERENCES players(uid) ON DELETE CASCADE
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS sessions (
    token_hash BINARY(32) PRIMARY KEY,
    uid CHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    expires_ms BIGINT NOT NULL,
    INDEX (expires_ms),
    FOREIGN KEY (uid) REFERENCES players(uid) ON DELETE CASCADE
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS ranks (
    map_index TINYINT UNSIGNED NOT NULL,
    rune_type TINYINT UNSIGNED NOT NULL,
    uid CHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    name VARCHAR(32) NOT NULL,
    wave INT UNSIGNED NOT NULL,
    score BIGINT UNSIGNED NOT NULL,
    PRIMARY KEY (map_index, rune_type, uid),
    INDEX leaderboard (map_index, rune_type, wave DESC, score DESC, uid),
    FOREIGN KEY (uid) REFERENCES players(uid) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS gift_codes (
    code VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin PRIMARY KEY,
    rewards JSON NOT NULL,
    enabled BOOLEAN NOT NULL DEFAULT TRUE
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS gift_requests (
    uid CHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    request_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    input_code VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (uid, request_id),
    FOREIGN KEY (uid) REFERENCES players(uid) ON DELETE CASCADE
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS gift_claims (
    uid CHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    code VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    request_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    rewards JSON NOT NULL,
    PRIMARY KEY (uid, code),
    FOREIGN KEY (uid, request_id) REFERENCES gift_requests(uid, request_id) ON DELETE CASCADE
) ENGINE=InnoDB;

-- A single channel sequencer ensures IDs become visible in commit order.
CREATE TABLE IF NOT EXISTS chat_head (
    channel TINYINT PRIMARY KEY,
    last_id BIGINT NOT NULL
) ENGINE=InnoDB;

INSERT INTO chat_head(channel,last_id) VALUES(1,0)
    ON DUPLICATE KEY UPDATE channel=channel;

CREATE TABLE IF NOT EXISTS chat_messages (
    id BIGINT PRIMARY KEY,
    uid CHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    request_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    name VARCHAR(32) NOT NULL,
    body VARCHAR(200) NOT NULL,
    sent_ms BIGINT NOT NULL,
    UNIQUE KEY dedup (uid,request_id),
    FOREIGN KEY (uid) REFERENCES players(uid) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

-- Exact JSON bytes are kept for digest-checked cache reads.
CREATE TABLE IF NOT EXISTS jade_profiles (
    uid CHAR(32) CHARACTER SET ascii COLLATE ascii_bin PRIMARY KEY,
    snapshot MEDIUMBLOB NOT NULL,
    snapshot_hash BINARY(32) NOT NULL,
    updated_at TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    FOREIGN KEY (uid) REFERENCES players(uid) ON DELETE CASCADE
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS jade_battles (
    uid CHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    battle_id CHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    timeline MEDIUMBLOB NOT NULL,
    timeline_hash BINARY(32) NOT NULL,
    ready_ms BIGINT NOT NULL,
    region INT NOT NULL,
    tier INT NOT NULL,
    win BOOLEAN NOT NULL,
    loot JSON NOT NULL,
    dust INT NOT NULL,
    settled BOOLEAN NOT NULL DEFAULT FALSE,
    active TINYINT GENERATED ALWAYS AS (IF(settled,NULL,1)) STORED,
    PRIMARY KEY (uid,battle_id),
    UNIQUE KEY one_active (uid,active),
    FOREIGN KEY (uid) REFERENCES players(uid) ON DELETE CASCADE
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS jade_first_rewards (
    uid CHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    reward_key VARCHAR(48) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    claimed BOOLEAN NOT NULL,
    award JSON NOT NULL,
    PRIMARY KEY (uid,reward_key),
    FOREIGN KEY (uid) REFERENCES players(uid) ON DELETE CASCADE
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS jade_hunt_reviews (
    uid CHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    battle_id CHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    boss INT NOT NULL,
    region INT NOT NULL,
    tier INT NOT NULL,
    duration_ms INT NOT NULL,
    snapshot JSON NOT NULL,
    PRIMARY KEY (uid,battle_id),
    KEY hunt_fastest (uid,boss,region,tier,duration_ms),
    FOREIGN KEY (uid,battle_id) REFERENCES jade_battles(uid,battle_id) ON DELETE CASCADE
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS jade_requests (
    uid CHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    request_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    input_hash BINARY(32) NOT NULL,
    battle_id CHAR(32) CHARACTER SET ascii COLLATE ascii_bin NULL,
    PRIMARY KEY (uid,request_id),
    FOREIGN KEY (uid) REFERENCES players(uid) ON DELETE CASCADE
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS turn_sessions (
    battle_id CHAR(32) CHARACTER SET ascii COLLATE ascii_bin PRIMARY KEY,
    mode VARCHAR(16) NOT NULL,
    snapshot MEDIUMBLOB NOT NULL,
    created_at TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3)
) ENGINE=InnoDB;
