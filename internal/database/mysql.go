package database

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/go-sql-driver/mysql"
	"siato-spc/internal/config"
)

func Open(cfg config.DatabaseConfig) (*sql.DB, error) {
	dsnConfig := mysql.Config{
		User:                 cfg.User,
		Passwd:               cfg.Password,
		Net:                  "tcp",
		Addr:                 cfg.Host + ":" + cfg.Port,
		DBName:               cfg.Name,
		ParseTime:            true,
		Loc:                  time.UTC,
		AllowNativePasswords: true,
	}
	dsn := dsnConfig.FormatDSN()

	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return nil, fmt.Errorf("sql.Open: %w", err)
	}
	db.SetMaxOpenConns(cfg.MaxOpenConns)
	db.SetMaxIdleConns(cfg.MaxIdleConns)
	db.SetConnMaxLifetime(cfg.ConnMaxLifetime)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("ping MySQL: %w", err)
	}
	if err := migrate(ctx, db); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrasi database Go: %w", err)
	}
	return db, nil
}

func migrate(ctx context.Context, db *sql.DB) error {
	userColumns := []struct {
		name       string
		definition string
	}{
		{"GoPasswordHash", "LONGTEXT NULL"},
		{"GoPasswordResetRequired", "TINYINT(1) NOT NULL DEFAULT 1"},
		{"GoPasswordUpdatedAt", "DATETIME(6) NULL"},
	}
	for _, column := range userColumns {
		var count int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = 'users' AND column_name = ?`, column.name).Scan(&count); err != nil {
			return err
		}
		if count == 0 {
			if _, err := db.ExecContext(ctx, "ALTER TABLE users ADD COLUMN `"+column.name+"` "+column.definition); err != nil {
				return err
			}
		}
	}
	legacyUserColumns := []string{"PasswordHash", "ConcurrencyStamp"}
	for _, column := range legacyUserColumns {
		var count int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = 'users' AND column_name = ?`, column).Scan(&count); err != nil {
			return err
		}
		if count == 1 {
			if _, err := db.ExecContext(ctx, "ALTER TABLE users DROP COLUMN `"+column+"`"); err != nil {
				return err
			}
		}
	}

	const sessionsTable = `
CREATE TABLE IF NOT EXISTS go_auth_sessions (
    token_hash CHAR(64) NOT NULL,
    user_id VARCHAR(255) NOT NULL,
    csrf_token CHAR(64) NOT NULL,
    security_stamp TEXT NULL,
    expires_at DATETIME(6) NOT NULL,
    created_at DATETIME(6) NOT NULL,
    last_seen_at DATETIME(6) NOT NULL,
    remember_me TINYINT(1) NOT NULL DEFAULT 0,
    ip_address VARCHAR(45) NULL,
    user_agent VARCHAR(500) NULL,
    PRIMARY KEY (token_hash),
    KEY IX_go_auth_sessions_user_id (user_id),
    KEY IX_go_auth_sessions_expires_at (expires_at),
    CONSTRAINT FK_go_auth_sessions_users_user_id
        FOREIGN KEY (user_id) REFERENCES users (Id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`
	_, err := db.ExecContext(ctx, sessionsTable)
	if err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, `DELETE s FROM go_auth_sessions s JOIN users u ON u.Id = s.user_id WHERE u.GoPasswordResetRequired = 1`); err != nil {
		return err
	}
	const resetTokensTable = `
CREATE TABLE IF NOT EXISTS go_password_reset_tokens (
    token_hash CHAR(64) NOT NULL,
    user_id VARCHAR(255) NOT NULL,
    expires_at DATETIME(6) NOT NULL,
    created_at DATETIME(6) NOT NULL,
    used_at DATETIME(6) NULL,
    PRIMARY KEY (token_hash),
    KEY IX_go_password_reset_tokens_user_id (user_id),
    KEY IX_go_password_reset_tokens_expires_at (expires_at),
    CONSTRAINT FK_go_password_reset_tokens_users_user_id
        FOREIGN KEY (user_id) REFERENCES users (Id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`
	if _, err = db.ExecContext(ctx, resetTokensTable); err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS campus_identity (
		id TINYINT NOT NULL PRIMARY KEY,
		name VARCHAR(150) NOT NULL,
		unit_name VARCHAR(150) NOT NULL,
		address VARCHAR(500) NOT NULL,
		email VARCHAR(150) NOT NULL,
		phone VARCHAR(50) NOT NULL,
		logo LONGBLOB NULL,
		logo_mime VARCHAR(30) NULL,
		updated_at DATETIME(6) NOT NULL
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS prospective_students (
	 id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
	 pmb_registration_id VARCHAR(100) NOT NULL,
	 pmb_person_id VARCHAR(100) NULL,
	 application_number VARCHAR(50) NOT NULL,
	 name VARCHAR(150) NOT NULL,
	 intake_year INT NOT NULL,
	 admission_wave VARCHAR(100) NOT NULL DEFAULT '',
	 admission_path VARCHAR(100) NOT NULL DEFAULT '',
	 pmb_program_code VARCHAR(50) NOT NULL DEFAULT '',
	 program_name VARCHAR(150) NOT NULL DEFAULT '',
	 study_program_id BIGINT NULL,
	 education_level VARCHAR(30) NOT NULL DEFAULT '',
	 class_program VARCHAR(100) NOT NULL DEFAULT '',
	 phone VARCHAR(50) NOT NULL DEFAULT '',
	 email VARCHAR(150) NOT NULL DEFAULT '',
	 status VARCHAR(50) NOT NULL DEFAULT 'REGISTERED',
	 nim VARCHAR(30) NOT NULL DEFAULT '',
	 student_id BIGINT NULL,
	 source_updated_at DATETIME(6) NULL,
	 synced_at DATETIME(6) NULL,
	 created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
	 updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
	 UNIQUE KEY UX_cmhs_pmb_registration (pmb_registration_id),
	 UNIQUE KEY UX_cmhs_intake_application (intake_year,application_number),
	 KEY IX_cmhs_intake_status (intake_year,status),
	 KEY IX_cmhs_program (study_program_id),
	 KEY IX_cmhs_student (student_id)
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci`)
	if err != nil {
		return err
	}
	for _, definition := range []string{
		`CREATE TABLE IF NOT EXISTS cmhs_payments (id BIGINT AUTO_INCREMENT PRIMARY KEY,invoice_id BIGINT NOT NULL,amount DECIMAL(18,2) NOT NULL,payment_date DATETIME NOT NULL,payment_method VARCHAR(30) NOT NULL,reference_number VARCHAR(100) NOT NULL DEFAULT '',status VARCHAR(20) NOT NULL DEFAULT 'PENDING',received_by_id VARCHAR(255) NOT NULL,verified_by_id VARCHAR(255) NULL,verified_at DATETIME NULL,reason VARCHAR(500) NOT NULL DEFAULT '',created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,KEY IX_cmhs_payment_invoice(invoice_id),KEY IX_cmhs_payment_status_date(status,payment_date)) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
		`CREATE TABLE IF NOT EXISTS cmhs_tariffs (id BIGINT AUTO_INCREMENT PRIMARY KEY,name VARCHAR(150) NOT NULL,charge_type_id BIGINT NOT NULL,admission_year_id BIGINT NOT NULL,wave_id BIGINT NULL,path_id BIGINT NULL,study_program_id BIGINT NULL,amount DECIMAL(18,2) NOT NULL,due_days INT NOT NULL DEFAULT 7,is_active TINYINT NOT NULL DEFAULT 1,updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
		`CREATE TABLE IF NOT EXISTS cmhs_invoices (id BIGINT AUTO_INCREMENT PRIMARY KEY,prospective_student_id BIGINT NOT NULL,tariff_id BIGINT NOT NULL,description VARCHAR(150) NOT NULL,charge_type_id BIGINT NOT NULL,amount DECIMAL(18,2) NOT NULL,due_date DATE NOT NULL,status VARCHAR(20) NOT NULL DEFAULT 'UNPAID',created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,UNIQUE KEY UX_cmhs_tariff(prospective_student_id,tariff_id)) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
		`CREATE TABLE IF NOT EXISTS admission_years (id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,pmb_id VARCHAR(100) NULL UNIQUE,code VARCHAR(50) NOT NULL UNIQUE,name VARCHAR(150) NOT NULL,is_active TINYINT(1) NOT NULL DEFAULT 1,synced_at DATETIME(6) NULL,created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6)) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
		`CREATE TABLE IF NOT EXISTS admission_waves (id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,admission_year_id BIGINT NOT NULL,pmb_id VARCHAR(100) NULL UNIQUE,code VARCHAR(50) NOT NULL,name VARCHAR(150) NOT NULL,is_active TINYINT(1) NOT NULL DEFAULT 1,synced_at DATETIME(6) NULL,created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),UNIQUE KEY UX_admission_wave_year_code(admission_year_id,code),FOREIGN KEY(admission_year_id) REFERENCES admission_years(id)) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
		`CREATE TABLE IF NOT EXISTS admission_paths (id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,pmb_id VARCHAR(100) NULL UNIQUE,code VARCHAR(50) NOT NULL UNIQUE,name VARCHAR(150) NOT NULL,is_active TINYINT(1) NOT NULL DEFAULT 1,synced_at DATETIME(6) NULL,created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6)) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
	} {
		if _, err = db.ExecContext(ctx, definition); err != nil {
			return err
		}
	}
	return nil
}
