CREATE TABLE IF NOT EXISTS players (
    uid CHAR(32) CHARACTER SET ascii COLLATE ascii_bin PRIMARY KEY,
    guest_hash BINARY(32) NOT NULL UNIQUE,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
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
