package httpserver

import (
	"database/sql"
	"errors"
	"github.com/gin-gonic/gin"
	"siato-spc/internal/auth"
	"siato-spc/internal/config"
	"strings"
)

type prospectiveStudentsHandlers struct {
	cfg config.Config
	db  *sql.DB
}
type prospectiveStudent struct {
	ID                                                                                                   int64
	RegistrationID, PersonID, Number, Name                                                               string
	IntakeYear                                                                                           int
	Wave, Path, ProgramCode, Program, Level, Class, Phone, Email, Status, NIM, SourceUpdatedAt, SyncedAt string
}

const cmhsSelect = `SELECT id,pmb_registration_id,COALESCE(pmb_person_id,''),application_number,name,intake_year,admission_wave,admission_path,pmb_program_code,program_name,education_level,class_program,phone,email,status,nim,COALESCE(DATE_FORMAT(source_updated_at,'%d/%m/%Y %H:%i'),''),COALESCE(DATE_FORMAT(synced_at,'%d/%m/%Y %H:%i'),'') FROM prospective_students`

func scanCMHS(row interface{ Scan(...any) error }, x *prospectiveStudent) error {
	return row.Scan(&x.ID, &x.RegistrationID, &x.PersonID, &x.Number, &x.Name, &x.IntakeYear, &x.Wave, &x.Path, &x.ProgramCode, &x.Program, &x.Level, &x.Class, &x.Phone, &x.Email, &x.Status, &x.NIM, &x.SourceUpdatedAt, &x.SyncedAt)
}
func (h prospectiveStudentsHandlers) index(c *gin.Context) {
	search, year, status := strings.TrimSpace(c.Query("search")), c.Query("intake_year"), c.Query("status")
	where := " WHERE 1=1"
	args := []any{}
	if search != "" {
		where += " AND (application_number LIKE ? OR name LIKE ? OR program_name LIKE ?)"
		v := "%" + search + "%"
		args = append(args, v, v, v)
	}
	if parsePositiveID(year) > 0 {
		where += " AND intake_year=?"
		args = append(args, year)
	}
	if status != "" {
		where += " AND status=?"
		args = append(args, status)
	}
	var total int
	if err := h.db.QueryRowContext(c.Request.Context(), "SELECT COUNT(*) FROM prospective_students"+where, args...).Scan(&total); err != nil {
		c.AbortWithError(500, err)
		return
	}
	page := newPagination(c, total, 20, "/prospective-students")
	rows, err := h.db.QueryContext(c.Request.Context(), cmhsSelect+where+" ORDER BY intake_year DESC,application_number,id LIMIT ? OFFSET ?", append(append([]any{}, args...), 20, page.Offset)...)
	if err != nil {
		c.AbortWithError(500, err)
		return
	}
	items := []prospectiveStudent{}
	for rows.Next() {
		var x prospectiveStudent
		if err = scanCMHS(rows, &x); err != nil {
			rows.Close()
			c.AbortWithError(500, err)
			return
		}
		items = append(items, x)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		c.AbortWithError(500, err)
		return
	}
	years, err := h.options(c, "SELECT DISTINCT CAST(intake_year AS CHAR) FROM prospective_students ORDER BY intake_year DESC")
	if err != nil {
		c.AbortWithError(500, err)
		return
	}
	statuses, err := h.options(c, "SELECT DISTINCT status FROM prospective_students ORDER BY status")
	if err != nil {
		c.AbortWithError(500, err)
		return
	}
	d := (studentsHandlers{cfg: h.cfg, db: h.db}).baseData(auth.CurrentPrincipal(c), "Calon Mahasiswa")
	d["ActiveMenu"] = "prospective-students"
	d["Items"] = items
	d["Search"] = search
	d["SelectedYear"] = year
	d["SelectedStatus"] = status
	d["Years"] = years
	d["Statuses"] = statuses
	applyPagination(d, page, total)
	c.Header("Cache-Control", "no-store")
	c.HTML(200, "prospective-students/index.html", d)
}
func (h prospectiveStudentsHandlers) options(c *gin.Context, q string) ([]string, error) {
	rs, err := h.db.QueryContext(c.Request.Context(), q)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	out := []string{}
	for rs.Next() {
		var s string
		if err = rs.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rs.Err()
}
func (h prospectiveStudentsHandlers) details(c *gin.Context) {
	id := parsePositiveID(c.Param("id"))
	if id == 0 {
		c.AbortWithStatus(404)
		return
	}
	var x prospectiveStudent
	err := scanCMHS(h.db.QueryRowContext(c.Request.Context(), cmhsSelect+" WHERE id=?", id), &x)
	if errors.Is(err, sql.ErrNoRows) {
		c.AbortWithStatus(404)
		return
	}
	if err != nil {
		c.AbortWithError(500, err)
		return
	}
	d := (studentsHandlers{cfg: h.cfg, db: h.db}).baseData(auth.CurrentPrincipal(c), "Detail Calon Mahasiswa")
	d["ActiveMenu"] = "prospective-students"
	d["CMHS"] = x
	p := auth.CurrentPrincipal(c)
	d["CanCreateInvoice"] = p.HasRole("Super Admin") || p.HasPermission("students.create")
	rs, billErr := h.db.QueryContext(c, `SELECT id,description,amount,DATE_FORMAT(due_date,'%d/%m/%Y'),status FROM cmhs_invoices WHERE prospective_student_id=? ORDER BY id DESC`, id)
	if billErr != nil {
		c.AbortWithError(500, billErr)
		return
	}
	bills := []cmhsBill{}
	for rs.Next() {
		var b cmhsBill
		var amount float64
		if billErr = rs.Scan(&b.ID, &b.Name, &amount, &b.Due, &b.Status); billErr != nil {
			rs.Close()
			c.AbortWithError(500, billErr)
			return
		}
		b.Amount = formatRupiah(amount)
		bills = append(bills, b)
	}
	billErr = rs.Err()
	rs.Close()
	if billErr != nil {
		c.AbortWithError(500, billErr)
		return
	}
	d["Bills"] = bills
	c.Header("Cache-Control", "no-store")
	c.HTML(200, "prospective-students/details.html", d)
}
