-- One compressed authoritative snapshot per account. A prefix of cleared
-- stages and its pending match always commit together under the player lock.
CREATE TABLE IF NOT EXISTS story_profiles (
    uid CHAR(32) CHARACTER SET ascii COLLATE ascii_bin PRIMARY KEY,
    snapshot MEDIUMBLOB NOT NULL,
    snapshot_hash BINARY(32) NOT NULL,
    updated_at TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    FOREIGN KEY (uid) REFERENCES players(uid) ON DELETE CASCADE
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS story_requests (
    uid CHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    request_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    input_hash BINARY(32) NOT NULL,
    PRIMARY KEY (uid,request_id),
    FOREIGN KEY (uid) REFERENCES players(uid) ON DELETE CASCADE
) ENGINE=InnoDB;

-- One recent settled run per stage. First proofs survive later runs.
CREATE TABLE IF NOT EXISTS story_reports (
    uid CHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    stage TINYINT UNSIGNED NOT NULL,
    match_id CHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    rev INT UNSIGNED NOT NULL,
    snapshot MEDIUMBLOB NOT NULL,
    PRIMARY KEY(uid,stage),
    UNIQUE KEY(uid,match_id),
    FOREIGN KEY (uid) REFERENCES players(uid) ON DELETE CASCADE
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS story_marks (
    uid CHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    stage TINYINT UNSIGNED NOT NULL,
    trial BOOLEAN NOT NULL,
    proof BLOB NOT NULL,
    PRIMARY KEY(uid,stage,trial),
    FOREIGN KEY (uid) REFERENCES players(uid) ON DELETE CASCADE
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS story_puzzles (
    uid CHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    mode VARCHAR(8) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    snapshot MEDIUMBLOB NOT NULL,
    snapshot_hash BINARY(32) NOT NULL,
    PRIMARY KEY(uid,mode),
    FOREIGN KEY (uid) REFERENCES players(uid) ON DELETE CASCADE
) ENGINE=InnoDB;
