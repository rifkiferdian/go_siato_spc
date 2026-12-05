package main

import (
	"context"
	"fmt"
	"log"
	"siato-spc/internal/config"
	"siato-spc/internal/database"
	"time"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}
	if cfg.Environment != "development" {
		log.Fatal("Data DEMO hanya boleh dibuat pada development")
	}
	db, err := database.Open(cfg.Database)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		log.Fatal(err)
	}
	defer tx.Rollback()
	run := func(q string, args ...any) {
		if _, e := tx.ExecContext(ctx, q, args...); e != nil {
			log.Fatal(e)
		}
	}
	run(`INSERT INTO admission_years(pmb_id,code,name) SELECT 'DEMO-Y2027','2027','2027/2028 (DEMO)' WHERE NOT EXISTS(SELECT 1 FROM admission_years WHERE code='2027' OR pmb_id='DEMO-Y2027')`)
	var year int64
	if err = tx.QueryRowContext(ctx, "SELECT id FROM admission_years WHERE code='2027'").Scan(&year); err != nil {
		log.Fatal(err)
	}
	for i := 1; i <= 2; i++ {
		code := fmt.Sprintf("DEMO-G%d", i)
		run(`INSERT INTO admission_waves(admission_year_id,pmb_id,code,name) SELECT ?,?,?,? WHERE NOT EXISTS(SELECT 1 FROM admission_waves WHERE admission_year_id=? AND code=?)`, year, code, code, fmt.Sprintf("Gelombang %d (DEMO)", i), year, code)
	}
	for _, p := range []struct{ code, name string }{{"DEMO-REG", "Reguler (DEMO)"}, {"DEMO-BEA", "Beasiswa (DEMO)"}} {
		run(`INSERT INTO admission_paths(pmb_id,code,name) SELECT ?,?,? WHERE NOT EXISTS(SELECT 1 FROM admission_paths WHERE code=?)`, p.code, p.code, p.name, p.code)
	}
	for _, b := range []struct {
		code, name string
		amount     int
	}{{"DEMO-FORM", "Formulir Pendaftaran (DEMO)", 200000}, {"DEMO-TES", "Tes Masuk (DEMO)", 150000}, {"DEMO-DAFTAR", "Daftar Ulang (DEMO)", 1500000}} {
		run(`INSERT INTO charge_types(code,name,description,is_active,created_at,updated_at) SELECT ?,?,'Contoh biaya CMHS',1,NOW(),NOW() WHERE NOT EXISTS(SELECT 1 FROM charge_types WHERE code=?)`, b.code, b.name, b.code)
		var charge int64
		if err = tx.QueryRowContext(ctx, "SELECT id FROM charge_types WHERE code=?", b.code).Scan(&charge); err != nil {
			log.Fatal(err)
		}
		run(`INSERT INTO cmhs_tariffs(name,charge_type_id,admission_year_id,amount,due_days,is_active) SELECT ?,?,?,?,7,1 WHERE NOT EXISTS(SELECT 1 FROM cmhs_tariffs WHERE name=? AND admission_year_id=?)`, b.name, charge, year, b.amount, b.name, year)
	}
	for i, name := range []string{"Alya Putri (DEMO)", "Bima Pratama (DEMO)", "Citra Lestari (DEMO)"} {
		number := fmt.Sprintf("DEMO-2027-%03d", i+1)
		run(`INSERT INTO prospective_students(pmb_registration_id,pmb_person_id,application_number,name,intake_year,admission_wave,admission_path,status,email) SELECT ?,?,?,?,2027,?,?,'REGISTERED',? WHERE NOT EXISTS(SELECT 1 FROM prospective_students WHERE pmb_registration_id=? OR (intake_year=2027 AND application_number=?))`, number, number, number, name, fmt.Sprintf("DEMO-G%d", i%2+1), "DEMO-REG", fmt.Sprintf("demo%d@example.invalid", i+1), number, number)
	}
	if err = tx.Commit(); err != nil {
		log.Fatal(err)
	}
	fmt.Println("Data DEMO CMHS siap: tahun 2027/2028, 2 gelombang, 2 jalur, 3 jenis biaya/tarif, dan 3 calon mahasiswa. Tagihan dapat dibuat melalui detail CMHS.")
}
