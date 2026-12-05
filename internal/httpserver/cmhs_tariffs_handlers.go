package httpserver

import (
	"database/sql"
	"fmt"
	"github.com/gin-gonic/gin"
	"siato-spc/internal/auth"
	"siato-spc/internal/config"
	"strconv"
	"strings"
	"time"
)

type cmhsTariffHandlers struct {
	cfg config.Config
	db  *sql.DB
}
type cmhsTariff struct {
	ID                                                        int64
	Name, ChargeID, YearID, WaveID, PathID, ProgramID, Amount string
	Days                                                      int
	Active                                                    bool
}
type cmhsTariffRow struct {
	ID                                              int64
	Name, Charge, Year, Wave, Path, Program, Amount string
	Days                                            int
	Active                                          bool
}
type cmhsBill struct {
	ID                        int64
	Name, Amount, Due, Status string
}

func (h cmhsTariffHandlers) base(c *gin.Context, title string) gin.H {
	return (studentsHandlers{cfg: h.cfg, db: h.db}).baseData(auth.CurrentPrincipal(c), title)
}
func (h cmhsTariffHandlers) index(c *gin.Context) {
	var total int
	if e := h.db.QueryRowContext(c, "SELECT COUNT(*) FROM cmhs_tariffs").Scan(&total); e != nil {
		c.AbortWithError(500, e)
		return
	}
	p := newPagination(c, total, 20, "/cmhs-tariffs")
	rs, e := h.db.QueryContext(c, `SELECT t.id,t.name,ct.name,y.name,COALESCE(w.name,'Semua'),COALESCE(a.name,'Semua'),COALESCE(sp.name,'Semua'),t.amount,t.due_days,t.is_active FROM cmhs_tariffs t JOIN charge_types ct ON ct.id=t.charge_type_id JOIN admission_years y ON y.id=t.admission_year_id LEFT JOIN admission_waves w ON w.id=t.wave_id LEFT JOIN admission_paths a ON a.id=t.path_id LEFT JOIN study_programs sp ON sp.id=t.study_program_id ORDER BY t.id DESC LIMIT ? OFFSET ?`, 20, p.Offset)
	if e != nil {
		c.AbortWithError(500, e)
		return
	}
	defer rs.Close()
	out := []cmhsTariffRow{}
	for rs.Next() {
		var x cmhsTariffRow
		var amount float64
		if e = rs.Scan(&x.ID, &x.Name, &x.Charge, &x.Year, &x.Wave, &x.Path, &x.Program, &amount, &x.Days, &x.Active); e != nil {
			c.AbortWithError(500, e)
			return
		}
		x.Amount = formatRupiah(amount)
		out = append(out, x)
	}
	d := h.base(c, "Tarif Pendaftaran CMHS")
	d["Items"] = out
	d["Saved"] = c.Query("saved")
	applyPagination(d, p, total)
	c.HTML(200, "cmhs-tariffs/index.html", d)
}
func (h cmhsTariffHandlers) render(c *gin.Context, x cmhsTariff, msg string) {
	d := h.base(c, "Tarif Pendaftaran CMHS")
	d["Form"] = x
	d["Error"] = msg
	queries := map[string]string{"Charges": "SELECT id,name FROM charge_types WHERE is_active=1", "Years": "SELECT id,name FROM admission_years", "Waves": "SELECT w.id,CONCAT(y.name,' / ',w.name) FROM admission_waves w JOIN admission_years y ON y.id=w.admission_year_id", "Paths": "SELECT id,name FROM admission_paths", "Programs": "SELECT id,name FROM study_programs"}
	for k, q := range queries {
		opts, e := (financialReportsHandlers{db: h.db}).options(c, q)
		if e != nil {
			c.AbortWithError(500, e)
			return
		}
		d[k] = opts
	}
	status := 200
	if msg != "" {
		status = 422
	}
	c.HTML(status, "cmhs-tariffs/form.html", d)
}
func (h cmhsTariffHandlers) form(c *gin.Context) {
	x := cmhsTariff{Days: 7, Active: true, Amount: "0"}
	if c.Param("id") != "" {
		e := h.db.QueryRowContext(c, `SELECT id,name,charge_type_id,admission_year_id,COALESCE(wave_id,''),COALESCE(path_id,''),COALESCE(study_program_id,''),amount,due_days,is_active FROM cmhs_tariffs WHERE id=?`, c.Param("id")).Scan(&x.ID, &x.Name, &x.ChargeID, &x.YearID, &x.WaveID, &x.PathID, &x.ProgramID, &x.Amount, &x.Days, &x.Active)
		if e != nil {
			c.AbortWithStatus(404)
			return
		}
	}
	h.render(c, x, "")
}
func (h cmhsTariffHandlers) save(c *gin.Context) {
	if !validSessionCSRF(auth.CurrentPrincipal(c), c.PostForm("csrf_token")) {
		c.AbortWithStatus(403)
		return
	}
	days, _ := strconv.Atoi(c.PostForm("days"))
	x := cmhsTariff{ID: parsePositiveID(c.Param("id")), Name: strings.TrimSpace(c.PostForm("name")), ChargeID: c.PostForm("charge_id"), YearID: c.PostForm("year_id"), WaveID: c.PostForm("wave_id"), PathID: c.PostForm("path_id"), ProgramID: c.PostForm("program_id"), Amount: c.PostForm("amount"), Days: days, Active: c.PostForm("active") == "1"}
	amount, e := strconv.ParseFloat(x.Amount, 64)
	if e != nil || amount < 0 || amount > 999999999999 || x.Name == "" || len(x.Name) > 150 || days < 1 || days > 365 {
		h.render(c, x, "Isi nama, nominal valid, dan batas pembayaran 1–365 hari.")
		return
	}
	var n int
	checks := []struct {
		q string
		v any
	}{{"SELECT COUNT(*) FROM charge_types WHERE id=? AND is_active=1", x.ChargeID}, {"SELECT COUNT(*) FROM admission_years WHERE id=?", x.YearID}}
	if x.WaveID != "" {
		checks = append(checks, struct {
			q string
			v any
		}{"SELECT COUNT(*) FROM admission_waves WHERE id=? AND admission_year_id=" + strconv.FormatInt(parsePositiveID(x.YearID), 10), x.WaveID})
	}
	if x.PathID != "" {
		checks = append(checks, struct {
			q string
			v any
		}{"SELECT COUNT(*) FROM admission_paths WHERE id=?", x.PathID})
	}
	if x.ProgramID != "" {
		checks = append(checks, struct {
			q string
			v any
		}{"SELECT COUNT(*) FROM study_programs WHERE id=?", x.ProgramID})
	}
	for _, check := range checks {
		if err := h.db.QueryRowContext(c, check.q, check.v).Scan(&n); err != nil || n != 1 {
			h.render(c, x, "Periksa jenis biaya dan sasaran tarif; gelombang harus sesuai tahun.")
			return
		}
	}
	args := []any{x.Name, x.ChargeID, x.YearID, nullableID(x.WaveID), nullableID(x.PathID), nullableID(x.ProgramID), x.Amount, x.Days, x.Active}
	q := `INSERT INTO cmhs_tariffs(name,charge_type_id,admission_year_id,wave_id,path_id,study_program_id,amount,due_days,is_active) VALUES(?,?,?,?,?,?,?,?,?)`
	if x.ID > 0 {
		q = `UPDATE cmhs_tariffs SET name=?,charge_type_id=?,admission_year_id=?,wave_id=?,path_id=?,study_program_id=?,amount=?,due_days=?,is_active=?,updated_at=NOW() WHERE id=?`
		args = append(args, x.ID)
	}
	if _, e = h.db.ExecContext(c, q, args...); e != nil {
		c.AbortWithError(500, e)
		return
	}
	c.Redirect(303, "/cmhs-tariffs?saved=1")
}

const matchingCMHSTariffs = ` FROM cmhs_tariffs t JOIN admission_years y ON y.id=t.admission_year_id JOIN charge_types ct ON ct.id=t.charge_type_id JOIN prospective_students s ON s.id=? LEFT JOIN admission_waves w ON w.id=t.wave_id LEFT JOIN admission_paths a ON a.id=t.path_id WHERE t.is_active=1 AND ct.is_active=1 AND y.is_active=1 AND (y.code=CAST(s.intake_year AS CHAR) OR y.code=CONCAT(s.intake_year,'/',s.intake_year+1)) AND (t.wave_id IS NULL OR (w.is_active=1 AND w.code=s.admission_wave)) AND (t.path_id IS NULL OR (a.is_active=1 AND a.code=s.admission_path)) AND (t.study_program_id IS NULL OR t.study_program_id=s.study_program_id)`

func (h cmhsTariffHandlers) preview(c *gin.Context) {
	id := parsePositiveID(c.Param("id"))
	var name string
	if e := h.db.QueryRowContext(c, "SELECT name FROM prospective_students WHERE id=?", id).Scan(&name); e != nil {
		c.AbortWithStatus(404)
		return
	}
	rs, e := h.db.QueryContext(c, `SELECT t.id,t.name,t.amount,t.due_days`+matchingCMHSTariffs+` AND NOT EXISTS(SELECT 1 FROM cmhs_invoices i WHERE i.prospective_student_id=s.id AND i.tariff_id=t.id) ORDER BY t.name`, id)
	if e != nil {
		c.AbortWithError(500, e)
		return
	}
	defer rs.Close()
	items := []cmhsBill{}
	loc, _ := time.LoadLocation("Asia/Jakarta")
	for rs.Next() {
		var x cmhsBill
		var amt float64
		var days int
		if e = rs.Scan(&x.ID, &x.Name, &amt, &days); e != nil {
			c.AbortWithError(500, e)
			return
		}
		x.Amount = formatRupiah(amt)
		x.Due = time.Now().In(loc).AddDate(0, 0, days).Format("02/01/2006")
		items = append(items, x)
	}
	d := h.base(c, "Buat Tagihan CMHS")
	d["Items"] = items
	d["CMHSID"] = id
	d["Name"] = name
	c.HTML(200, "cmhs-tariffs/preview.html", d)
}
func (h cmhsTariffHandlers) generate(c *gin.Context) {
	if !validSessionCSRF(auth.CurrentPrincipal(c), c.PostForm("csrf_token")) {
		c.AbortWithStatus(403)
		return
	}
	id := parsePositiveID(c.Param("id"))
	tariff := parsePositiveID(c.PostForm("tariff_id"))
	if tariff == 0 {
		c.AbortWithStatus(422)
		return
	}
	tx, e := h.db.BeginTx(c, nil)
	if e != nil {
		c.AbortWithError(500, e)
		return
	}
	defer tx.Rollback()
	var name string
	var amount string
	var charge int64
	var days int
	e = tx.QueryRowContext(c, `SELECT t.name,t.amount,t.charge_type_id,t.due_days`+matchingCMHSTariffs+` AND t.id=? FOR UPDATE`, id, tariff).Scan(&name, &amount, &charge, &days)
	if e != nil {
		c.AbortWithStatus(422)
		return
	}
	loc, _ := time.LoadLocation("Asia/Jakarta")
	due := time.Now().In(loc).AddDate(0, 0, days).Format("2006-01-02")
	_, e = tx.ExecContext(c, `INSERT INTO cmhs_invoices(prospective_student_id,tariff_id,description,charge_type_id,amount,due_date) VALUES(?,?,?,?,?,?)`, id, tariff, name, charge, amount, due)
	if e != nil {
		c.String(422, "Tagihan sudah dibuat atau gagal disimpan. Silakan kembali dan periksa tagihan CMHS.")
		return
	}
	if e = tx.Commit(); e != nil {
		c.AbortWithError(500, e)
		return
	}
	c.Redirect(303, fmt.Sprintf("/prospective-students/%d", id))
}

var _ = sql.ErrNoRows
