CREATE TABLE IF NOT EXISTS registration.journal_cutover (
    id TINYINT NOT NULL PRIMARY KEY,
    completed_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6)
) ENGINE=InnoDB;

DROP PROCEDURE IF EXISTS registration.move_legacy_journal;
DELIMITER //
CREATE PROCEDURE registration.move_legacy_journal()
BEGIN
    DECLARE legacy_exists BOOLEAN DEFAULT FALSE;
    DECLARE target_exists BOOLEAN DEFAULT FALSE;

    SELECT EXISTS (
        SELECT 1 FROM information_schema.tables
        WHERE table_schema = 'auth' AND table_name = 'registration_transactions'
    ) INTO legacy_exists;

    IF EXISTS (SELECT 1 FROM registration.journal_cutover WHERE id = 1) THEN
        IF legacy_exists THEN
            IF EXISTS (SELECT 1 FROM auth.registration_transactions) THEN
                SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'Legacy Auth journal has new transactions after cutover';
            END IF;
        END IF;
    ELSE
        IF legacy_exists THEN
            IF (SELECT COUNT(*) FROM information_schema.columns
                WHERE table_schema = 'auth' AND table_name = 'registration_transactions'
                  AND column_name IN ('transaction_id', 'user_id', 'state', 'created_at', 'updated_at',
                                      'lease_owner', 'lease_until', 'lease_epoch', 'request_id')) <> 9 THEN
                SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'Upgrade legacy Auth journal schema before cutover';
            END IF;

            SELECT EXISTS (
                SELECT 1 FROM information_schema.tables
                WHERE table_schema = 'registration' AND table_name = 'registration_transactions'
            ) INTO target_exists;

            IF target_exists THEN
                IF EXISTS (SELECT 1 FROM registration.registration_transactions) THEN
                    SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'Registration already has transactions; reconcile before cutover';
                END IF;
                RENAME TABLE registration.registration_transactions TO registration.registration_transactions_before_cutover,
                             auth.registration_transactions TO registration.registration_transactions;
            ELSE
                RENAME TABLE auth.registration_transactions TO registration.registration_transactions;
            END IF;
        END IF;

        INSERT INTO registration.journal_cutover (id) VALUES (1);
    END IF;
END//
DELIMITER ;
CALL registration.move_legacy_journal();
DROP PROCEDURE registration.move_legacy_journal;
