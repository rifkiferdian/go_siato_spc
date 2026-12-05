package httpserver

import (
	"database/sql"
	"errors"
	"github.com/gin-gonic/gin"
	"siato-spc/internal/auth"
	"siato-spc/internal/config"
	"strconv"
	"strings"
)

type admissionMasterHandlers struct {
	cfg                config.Config
	db                 *sql.DB
	table, path, title string
	wave               bool
}
type admissionMasterItem struct {
	ID                                  int64
	Code, Name, PMBID, YearID, YearName string
	Active                              bool
}

func (h admissionMasterHandlers) base(c *gin.Context) gin.H {
	d := (studentsHandlers{cfg: h.cfg, db: h.db}).baseData(auth.CurrentPrincipal(c), h.title)
	d["Path"] = h.path
	d["Wave"] = h.wave
	return d
}
func (h admissionMasterHandlers) years(c *gin.Context) ([]admissionMasterItem, error) {
	rs, e := h.db.QueryContext(c.Request.Context(), "SELECT id,name FROM admission_years ORDER BY code DESC")
	if e != nil {
		return nil, e
	}
	defer rs.Close()
	out := []admissionMasterItem{}
	for rs.Next() {
		var x admissionMasterItem
		if e = rs.Scan(&x.ID, &x.Name); e != nil {
			return nil, e
		}
		out = append(out, x)
	}
	return out, rs.Err()
}
func (h admissionMasterHandlers) index(c *gin.Context) {
	search := strings.TrimSpace(c.Query("search"))
	where := " WHERE 1=1"
	args := []any{}
	if search != "" {
		where += " AND (m.code LIKE ? OR m.name LIKE ? OR m.pmb_id LIKE ?)"
		s := "%" + search + "%"
		args = append(args, s, s, s)
	}
	from := " FROM " + h.table + " m"
	yearSelect := "'',''"
	if h.wave {
		from += " JOIN admission_years y ON y.id=m.admission_year_id"
		yearSelect = "CAST(y.id AS CHAR),y.name"
		if parsePositiveID(c.Query("year")) > 0 {
			where += " AND y.id=?"
			args = append(args, c.Query("year"))
		}
	}
	var count int
	if e := h.db.QueryRowContext(c.Request.Context(), "SELECT COUNT(*)"+from+where, args...).Scan(&count); e != nil {
		c.AbortWithError(500, e)
		return
	}
	page := newPagination(c, count, 20, h.path)
	rs, e := h.db.QueryContext(c.Request.Context(), "SELECT m.id,m.code,m.name,COALESCE(m.pmb_id,''),m.is_active,"+yearSelect+from+where+" ORDER BY m.code DESC,m.id DESC LIMIT ? OFFSET ?", append(append([]any{}, args...), 20, page.Offset)...)
	if e != nil {
		c.AbortWithError(500, e)
		return
	}
	items := []admissionMasterItem{}
	for rs.Next() {
		var x admissionMasterItem
		if e = rs.Scan(&x.ID, &x.Code, &x.Name, &x.PMBID, &x.Active, &x.YearID, &x.YearName); e != nil {
			rs.Close()
			c.AbortWithError(500, e)
			return
		}
		items = append(items, x)
	}
	e = rs.Err()
	rs.Close()
	if e != nil {
		c.AbortWithError(500, e)
		return
	}
	d := h.base(c)
	d["Items"] = items
	d["Search"] = search
	d["SelectedYear"] = c.Query("year")
	d["Saved"] = c.Query("saved") == "1"
	p := auth.CurrentPrincipal(c)
	d["CanCreate"] = p.HasRole("Super Admin") || p.HasPermission("students.create")
	d["CanUpdate"] = p.HasRole("Super Admin") || p.HasPermission("students.update")
	if h.wave {
		ys, err := h.years(c)
		if err != nil {
			c.AbortWithError(500, err)
			return
		}
		d["Years"] = ys
	}
	applyPagination(d, page, count)
	c.Header("Cache-Control", "no-store")
	c.HTML(200, "admissions/index.html", d)
}
func (h admissionMasterHandlers) find(c *gin.Context, id int64) (admissionMasterItem, error) {
	var x admissionMasterItem
	year := "''"
	if h.wave {
		year = "CAST(admission_year_id AS CHAR)"
	}
	e := h.db.QueryRowContext(c.Request.Context(), "SELECT id,code,name,COALESCE(pmb_id,''),is_active,"+year+" FROM "+h.table+" WHERE id=?", id).Scan(&x.ID, &x.Code, &x.Name, &x.PMBID, &x.Active, &x.YearID)
	return x, e
}
func (h admissionMasterHandlers) render(c *gin.Context, status int, x admissionMasterItem, message string) {
	d := h.base(c)
	d["Form"] = x
	d["Error"] = message
	if h.wave {
		ys, e := h.years(c)
		if e != nil {
			c.AbortWithError(500, e)
			return
		}
		d["Years"] = ys
	}
	c.Header("Cache-Control", "no-store")
	c.HTML(status, "admissions/form.html", d)
}
func (h admissionMasterHandlers) createForm(c *gin.Context) {
	h.render(c, 200, admissionMasterItem{Active: true}, "")
}
func (h admissionMasterHandlers) editForm(c *gin.Context) {
	x, e := h.find(c, parsePositiveID(c.Param("id")))
	if errors.Is(e, sql.ErrNoRows) {
		c.AbortWithStatus(404)
		return
	}
	if e != nil {
		c.AbortWithError(500, e)
		return
	}
	h.render(c, 200, x, "")
}
func (h admissionMasterHandlers) save(c *gin.Context) {
	if !validSessionCSRF(auth.CurrentPrincipal(c), c.PostForm("csrf_token")) {
		c.AbortWithStatus(403)
		return
	}
	id := parsePositiveID(c.Param("id"))
	if c.Param("id") != "" {
		if _, e := h.find(c, id); errors.Is(e, sql.ErrNoRows) {
			c.AbortWithStatus(404)
			return
		} else if e != nil {
			c.AbortWithError(500, e)
			return
		}
	}
	x := admissionMasterItem{ID: id, Code: strings.TrimSpace(c.PostForm("code")), Name: strings.TrimSpace(c.PostForm("name")), PMBID: strings.TrimSpace(c.PostForm("pmb_id")), YearID: c.PostForm("year_id"), Active: c.PostForm("active") == "1"}
	if x.Code == "" || x.Name == "" || len(x.Code) > 50 || len(x.Name) > 150 || len(x.PMBID) > 100 {
		h.render(c, 422, x, "Kode dan nama wajib diisi. Kode maksimal 50, nama 150, dan ID PMB 100 karakter.")
		return
	}
	if h.wave {
		var n int
		if e := h.db.QueryRowContext(c.Request.Context(), "SELECT COUNT(*) FROM admission_years WHERE id=?", parsePositiveID(x.YearID)).Scan(&n); e != nil {
			c.AbortWithError(500, e)
			return
		}
		if n == 0 {
			h.render(c, 422, x, "Pilih tahun penerimaan yang valid.")
			return
		}
	}
	duplicate := "SELECT COUNT(*) FROM " + h.table + " WHERE id<>? AND ("
	args := []any{id}
	if h.wave {
		duplicate += "(code=? AND admission_year_id=?)"
		args = append(args, x.Code, x.YearID)
	} else {
		duplicate += "code=?"
		args = append(args, x.Code)
	}
	duplicate += " OR (pmb_id=? AND ?<>''))"
	args = append(args, x.PMBID, x.PMBID)
	var n int
	if e := h.db.QueryRowContext(c.Request.Context(), duplicate, args...).Scan(&n); e != nil {
		c.AbortWithError(500, e)
		return
	}
	if n > 0 {
		h.render(c, 422, x, "Kode atau ID PMB sudah digunakan. Kode gelombang harus unik pada tahun yang sama.")
		return
	}
	q := "INSERT INTO " + h.table + " (code,name,pmb_id,is_active"
	args = []any{x.Code, x.Name, nullableString(x.PMBID), x.Active}
	if id > 0 {
		q = "UPDATE " + h.table + " SET code=?,name=?,pmb_id=?,is_active=?"
		if h.wave {
			q += ",admission_year_id=?"
			args = append(args, x.YearID)
		}
		q += ",updated_at=UTC_TIMESTAMP(6) WHERE id=?"
		args = append(args, id)
	} else {
		if h.wave {
			q += ",admission_year_id"
			args = append(args, x.YearID)
		}
		q += ") VALUES(" + strings.TrimRight(strings.Repeat("?,", len(args)), ",") + ")"
	}
	if _, e := h.db.ExecContext(c.Request.Context(), q, args...); e != nil {
		c.AbortWithError(500, e)
		return
	}
	_ = strconv.Itoa(0)
	c.Redirect(303, h.path+"?saved=1")
}
