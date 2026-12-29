-- One player lock protects the roster, weekly awards, and action receipts.
CREATE TABLE IF NOT EXISTS roster_profiles (
    uid CHAR(32) CHARACTER SET ascii COLLATE ascii_bin PRIMARY KEY,
    snapshot JSON NOT NULL,
    FOREIGN KEY (uid) REFERENCES players(uid) ON DELETE CASCADE
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS roster_requests (
    uid CHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    request_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    input_hash BINARY(32) NOT NULL,
    results JSON NOT NULL,
    PRIMARY KEY (uid,request_id),
    FOREIGN KEY (uid) REFERENCES roster_profiles(uid) ON DELETE CASCADE
) ENGINE=InnoDB;
