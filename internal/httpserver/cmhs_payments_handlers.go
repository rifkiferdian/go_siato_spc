package httpserver

import (
	"database/sql"
	"encoding/csv"
	"fmt"
	"github.com/gin-gonic/gin"
	"siato-spc/internal/auth"
	"siato-spc/internal/config"
	"strconv"
	"strings"
	"time"
)

type cmhsPaymentsHandlers struct {
	cfg config.Config
	db  *sql.DB
}
type cmhsPayment struct {
	ID                                                                                                          int64
	Number, Name, Application, Description, Date, Method, Reference, Status, Receiver, Verifier, Reason, Amount string
	Value                                                                                                       float64
	CanVerify                                                                                                   bool
}

const cmhsPaymentFrom = ` FROM cmhs_payments p JOIN cmhs_invoices i ON i.id=p.invoice_id JOIN prospective_students s ON s.id=i.prospective_student_id `

func (h cmhsPaymentsHandlers) base(c *gin.Context, title string) gin.H {
	d := (studentsHandlers{cfg: h.cfg, db: h.db}).baseData(auth.CurrentPrincipal(c), title)
	p := auth.CurrentPrincipal(c)
	for key, permission := range map[string]string{"CanCreate": "payments.create", "CanVerify": "payments.verify", "CanReject": "payments.reject", "CanCancel": "payments.cancel", "CanExport": "reports.export"} {
		d[key] = p.HasRole("Super Admin") || p.HasPermission(permission)
	}
	return d
}
func cmhsPaymentFilter(c *gin.Context, report bool) (string, []any) {
	w := " WHERE 1=1"
	a := []any{}
	if report {
		w += " AND p.status='VERIFIED'"
	} else if s := c.Query("status"); s != "" {
		w += " AND p.status=?"
		a = append(a, s)
	}
	if s := strings.TrimSpace(c.Query("search")); s != "" {
		w += " AND (s.name LIKE ? OR s.application_number LIKE ? OR p.reference_number LIKE ?)"
		for j := 0; j < 3; j++ {
			a = append(a, "%"+s+"%")
		}
	}
	for _, field := range []string{"from", "to"} {
		v := c.Query(field)
		if c.Query("today") == "1" {
			loc, _ := time.LoadLocation("Asia/Jakarta")
			v = time.Now().In(loc).Format("2006-01-02")
		}
		if _, e := time.Parse("2006-01-02", v); e == nil {
			if field == "from" {
				w += " AND p.payment_date>=?"
			} else {
				w += " AND p.payment_date<DATE_ADD(?,INTERVAL 1 DAY)"
			}
			a = append(a, v)
		}
	}
	return w, a
}
func (h cmhsPaymentsHandlers) rows(c *gin.Context, w string, args []any, limit, offset int) ([]cmhsPayment, error) {
	q := `SELECT p.id,s.name,s.application_number,i.description,DATE_FORMAT(p.payment_date,'%d/%m/%Y %H:%i'),p.payment_method,p.reference_number,p.status,p.received_by_id,COALESCE(p.verified_by_id,''),p.reason,p.amount` + cmhsPaymentFrom + w + ` ORDER BY p.payment_date DESC,p.id DESC`
	if limit > 0 {
		q += " LIMIT ? OFFSET ?"
		args = append(append([]any{}, args...), limit, offset)
	}
	rs, e := h.db.QueryContext(c, q, args...)
	if e != nil {
		return nil, e
	}
	defer rs.Close()
	out := []cmhsPayment{}
	for rs.Next() {
		var x cmhsPayment
		if e = rs.Scan(&x.ID, &x.Name, &x.Application, &x.Description, &x.Date, &x.Method, &x.Reference, &x.Status, &x.Receiver, &x.Verifier, &x.Reason, &x.Value); e != nil {
			return nil, e
		}
		x.Number = fmt.Sprintf("PCM-%06d", x.ID)
		x.Amount = formatRupiah(x.Value)
		x.Method = paymentMethodLabel(x.Method)
		x.CanVerify = x.Status == "PENDING" && x.Receiver != auth.CurrentPrincipal(c).UserID
		out = append(out, x)
	}
	return out, rs.Err()
}
func (h cmhsPaymentsHandlers) index(c *gin.Context) {
	report := c.FullPath() == "/cmhs-payments/report"
	w, a := cmhsPaymentFilter(c, report)
	var count int
	var total float64
	if e := h.db.QueryRowContext(c, "SELECT COUNT(*),COALESCE(SUM(p.amount),0)"+cmhsPaymentFrom+w, a...).Scan(&count, &total); e != nil {
		c.AbortWithError(500, e)
		return
	}
	path := "/cmhs-payments"
	title := "Pembayaran CMHS"
	if report {
		path += "/report"
		title = "Rekap Pembayaran CMHS"
	}
	page := newPagination(c, count, 20, path)
	rows, e := h.rows(c, w, a, 20, page.Offset)
	if e != nil {
		c.AbortWithError(500, e)
		return
	}
	d := h.base(c, title)
	d["Report"], d["Path"], d["Items"], d["Total"], d["Query"] = report, path, rows, formatRupiah(total), c.Request.URL.RawQuery
	d["Search"], d["Status"], d["From"], d["To"], d["Result"] = c.Query("search"), c.Query("status"), c.Query("from"), c.Query("to"), c.Query("result")
	d["Today"] = c.Query("today")
	applyPagination(d, page, count)
	c.Header("Cache-Control", "no-store")
	c.HTML(200, "cmhs-payments/index.html", d)
}
func (h cmhsPaymentsHandlers) form(c *gin.Context) {
	d := h.base(c, "Catat Pembayaran CMHS")
	opts, e := (financialReportsHandlers{db: h.db}).options(c, `SELECT i.id,CONCAT(s.application_number,' · ',s.name,' · ',i.description,' · Rp ',i.amount) FROM cmhs_invoices i JOIN prospective_students s ON s.id=i.prospective_student_id WHERE i.amount>0 AND i.status NOT IN ('PAID','CANCELLED') AND NOT EXISTS(SELECT 1 FROM cmhs_payments p WHERE p.invoice_id=i.id AND p.status IN ('PENDING','VERIFIED')) ORDER BY s.name`)
	if e != nil {
		c.AbortWithError(500, e)
		return
	}
	d["Invoices"] = opts
	c.HTML(200, "cmhs-payments/form.html", d)
}
func (h cmhsPaymentsHandlers) create(c *gin.Context) {
	p := auth.CurrentPrincipal(c)
	if !validSessionCSRF(p, c.PostForm("csrf_token")) {
		c.AbortWithStatus(403)
		return
	}
	method := c.PostForm("method")
	if method != "CASH" && method != "BANK_TRANSFER" && method != "QRIS" {
		c.String(422, "Metode pembayaran tidak valid.")
		return
	}
	ref := strings.TrimSpace(c.PostForm("reference"))
	if len(ref) > 100 {
		c.String(422, "Referensi maksimal 100 karakter.")
		return
	}
	tx, e := h.db.BeginTx(c, nil)
	if e != nil {
		c.AbortWithError(500, e)
		return
	}
	defer tx.Rollback()
	var amount string
	var status string
	id := parsePositiveID(c.PostForm("invoice_id"))
	e = tx.QueryRowContext(c, "SELECT amount,status FROM cmhs_invoices WHERE id=? FOR UPDATE", id).Scan(&amount, &status)
	if e != nil || status == "PAID" || status == "CANCELLED" {
		c.String(422, "Tagihan tidak tersedia.")
		return
	}
	var n int
	e = tx.QueryRowContext(c, "SELECT COUNT(*) FROM cmhs_payments WHERE invoice_id=? AND status IN ('PENDING','VERIFIED')", id).Scan(&n)
	if e != nil {
		c.AbortWithError(500, e)
		return
	}
	v, _ := strconv.ParseFloat(amount, 64)
	if n > 0 || v <= 0 {
		c.String(422, "Tagihan sudah memiliki pembayaran aktif atau nominalnya nol.")
		return
	}
	loc, _ := time.LoadLocation("Asia/Jakarta")
	r, e := tx.ExecContext(c, `INSERT INTO cmhs_payments(invoice_id,amount,payment_date,payment_method,reference_number,received_by_id) VALUES(?,?,?,?,?,?)`, id, amount, time.Now().In(loc).Format("2006-01-02 15:04:05"), method, ref, p.UserID)
	if e != nil {
		c.AbortWithError(500, e)
		return
	}
	pid, _ := r.LastInsertId()
	if e = cmhsPaymentAudit(c, tx, pid, "CREATED", p.UserID, ""); e != nil {
		c.AbortWithError(500, e)
		return
	}
	if e = tx.Commit(); e != nil {
		c.AbortWithError(500, e)
		return
	}
	c.Redirect(303, "/cmhs-payments?result=created")
}
func cmhsPaymentAudit(c *gin.Context, tx *sql.Tx, id int64, action, user, reason string) error {
	_, e := tx.ExecContext(c, `INSERT INTO audit_logs(entity_type,entity_id,action,reason,performed_by_id,performed_at) VALUES('CMHSPayment',?,?,?,?,UTC_TIMESTAMP(6))`, id, action, nullableString(reason), user)
	return e
}
func (h cmhsPaymentsHandlers) verify(c *gin.Context) { h.change(c, "VERIFIED") }
func (h cmhsPaymentsHandlers) reject(c *gin.Context) { h.change(c, "REJECTED") }
func (h cmhsPaymentsHandlers) cancel(c *gin.Context) { h.change(c, "CANCELLED") }
func (h cmhsPaymentsHandlers) change(c *gin.Context, target string) {
	p := auth.CurrentPrincipal(c)
	if !validSessionCSRF(p, c.PostForm("csrf_token")) {
		c.AbortWithStatus(403)
		return
	}
	id := parsePositiveID(c.Param("id"))
	reason := strings.TrimSpace(c.PostForm("reason"))
	if target != "VERIFIED" && (reason == "" || len(reason) > 500) {
		c.Redirect(303, "/cmhs-payments?result=reason-required")
		return
	}
	tx, e := h.db.BeginTx(c, nil)
	if e != nil {
		c.AbortWithError(500, e)
		return
	}
	defer tx.Rollback()
	var invoice int64
	var status, receiver string
	e = tx.QueryRowContext(c, "SELECT invoice_id,status,received_by_id FROM cmhs_payments WHERE id=? FOR UPDATE", id).Scan(&invoice, &status, &receiver)
	if e != nil {
		c.AbortWithStatus(404)
		return
	}
	var invoiceStatus string
	if e = tx.QueryRowContext(c, "SELECT status FROM cmhs_invoices WHERE id=? FOR UPDATE", invoice).Scan(&invoiceStatus); e != nil {
		c.AbortWithError(500, e)
		return
	}
	if target == "VERIFIED" && receiver == p.UserID {
		c.Redirect(303, "/cmhs-payments?result=maker-checker")
		return
	}
	if status != "PENDING" && !(status == "VERIFIED" && target == "CANCELLED") {
		c.Redirect(303, "/cmhs-payments?result=invalid-status")
		return
	}
	if target == "VERIFIED" && invoiceStatus == "CANCELLED" {
		c.Redirect(303, "/cmhs-payments?result=invalid-status")
		return
	}
	_, e = tx.ExecContext(c, "UPDATE cmhs_payments SET status=?,verified_by_id=?,verified_at=UTC_TIMESTAMP(),reason=? WHERE id=?", target, p.UserID, reason, id)
	if e != nil {
		c.AbortWithError(500, e)
		return
	}
	if target == "VERIFIED" {
		_, e = tx.ExecContext(c, "UPDATE cmhs_invoices SET status='PAID' WHERE id=?", invoice)
	} else if status == "VERIFIED" {
		_, e = tx.ExecContext(c, "UPDATE cmhs_invoices SET status='UNPAID' WHERE id=?", invoice)
	}
	if e != nil {
		c.AbortWithError(500, e)
		return
	}
	if e = cmhsPaymentAudit(c, tx, id, target, p.UserID, reason); e != nil {
		c.AbortWithError(500, e)
		return
	}
	if e = tx.Commit(); e != nil {
		c.AbortWithError(500, e)
		return
	}
	c.Redirect(303, "/cmhs-payments?result=updated")
}
func (h cmhsPaymentsHandlers) print(c *gin.Context) {
	rows, e := h.rows(c, " WHERE p.id=?", []any{parsePositiveID(c.Param("id"))}, 0, 0)
	if e != nil {
		c.AbortWithError(500, e)
		return
	}
	if len(rows) == 0 || (rows[0].Status != "VERIFIED" && rows[0].Status != "CANCELLED") {
		c.AbortWithStatus(404)
		return
	}
	identity, e := loadCampusIdentity(c, h.db)
	if e != nil {
		c.AbortWithError(500, e)
		return
	}
	c.HTML(200, "cmhs-payments/print.html", gin.H{"Identity": identity, "Payment": rows[0]})
}
func (h cmhsPaymentsHandlers) export(c *gin.Context) {
	w, a := cmhsPaymentFilter(c, true)
	rows, e := h.rows(c, w, a, 0, 0)
	if e != nil {
		c.AbortWithError(500, e)
		return
	}
	if c.Query("format") == "pdf" {
		identity, err := loadCampusIdentity(c, h.db)
		if err != nil {
			c.AbortWithError(500, err)
			return
		}
		var total float64
		for _, x := range rows {
			total += x.Value
		}
		c.HTML(200, "cmhs-payments/report-print.html", gin.H{"Items": rows, "Identity": identity, "Total": formatRupiah(total), "From": c.Query("from"), "To": c.Query("to"), "Today": c.Query("today"), "Search": c.Query("search")})
		return
	}
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", "attachment; filename=rekap-pembayaran-cmhs.csv")
	c.Writer.Write([]byte{239, 187, 191})
	wri := csv.NewWriter(c.Writer)
	wri.Comma = ';'
	wri.Write([]string{"Nomor", "Pelamar", "Nama", "Tagihan", "Tanggal", "Metode", "Nominal"})
	for _, x := range rows {
		safe := func(s string) string {
			if strings.HasPrefix(s, "=") || strings.HasPrefix(s, "+") || strings.HasPrefix(s, "-") || strings.HasPrefix(s, "@") {
				return "'" + s
			}
			return s
		}
		wri.Write([]string{x.Number, safe(x.Application), safe(x.Name), safe(x.Description), x.Date, x.Method, strconv.FormatFloat(x.Value, 'f', 2, 64)})
	}
	wri.Flush()
}
