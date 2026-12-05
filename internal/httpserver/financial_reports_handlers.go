package httpserver

import (
	"database/sql"
	"encoding/csv"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"siato-spc/internal/auth"
	"siato-spc/internal/config"
)

type financialReportsHandlers struct {
	cfg config.Config
	db  *sql.DB
}
type financialReportRow struct {
	Number, Student, NIM, Program, Period, Detail, Date, Status, Amount, Paid, Remaining string
	AmountValue, PaidValue, RemainingValue                                               float64
}
type financialReportTotals struct {
	Invoices, Payments, Outstanding, Overdue float64
	InvoiceCount, PaymentCount, OverdueCount int
}
type financialReportOption struct {
	ID    int64
	Label string
}

func reportTab(raw string) string {
	switch raw {
	case "invoices", "payments", "receivables", "overdue":
		return raw
	}
	return "summary"
}
func reportAmount(n float64) string { return formatRupiah(n) }
func reportPaymentDates(c *gin.Context) (string, string) {
	if reportTab(c.Query("tab")) != "payments" && c.FullPath() != "/reports/payments" && c.FullPath() != "/reports/payments/export" {
		return "", ""
	}
	if c.Query("date_preset") == "today" {
		jakarta, _ := time.LoadLocation("Asia/Jakarta")
		today := time.Now().In(jakarta).Format("2006-01-02")
		return today, today
	}
	valid := func(value string) string {
		if value == "" {
			return ""
		}
		if date, err := time.Parse("2006-01-02", value); err == nil && date.Format("2006-01-02") == value {
			return value
		}
		return ""
	}
	return valid(c.Query("date_from")), valid(c.Query("date_to"))
}
func reportTitle(tab string) string {
	switch tab {
	case "invoices":
		return "Laporan Tagihan"
	case "payments":
		return "Laporan Pembayaran"
	case "receivables":
		return "Laporan Piutang"
	case "overdue":
		return "Laporan Tunggakan"
	}
	return "Ringkasan Keuangan"
}
func (h financialReportsHandlers) filterLabels(c *gin.Context) (string, string) {
	period, program := "Semua periode", "Semua program studi"
	if id := parsePositiveID(c.Query("academic_period_id")); id > 0 {
		_ = h.db.QueryRowContext(c.Request.Context(), "SELECT CONCAT(code,' · ',academic_year,' / ',semester) FROM academic_periods WHERE id=?", id).Scan(&period)
	}
	if id := parsePositiveID(c.Query("study_program_id")); id > 0 {
		_ = h.db.QueryRowContext(c.Request.Context(), "SELECT CONCAT(code,' · ',name) FROM study_programs WHERE id=?", id).Scan(&program)
	}
	return period, program
}

func (h financialReportsHandlers) filters(c *gin.Context) (string, string, []any, string, string, []any) {
	period, program := c.Query("academic_period_id"), c.Query("study_program_id")
	invoiceWhere, paymentWhere := " WHERE 1=1", " WHERE p.status='VERIFIED'"
	invoiceArgs, paymentArgs := []any{}, []any{}
	if parsePositiveID(period) > 0 {
		invoiceWhere += " AND i.academic_period_id=?"
		invoiceArgs = append(invoiceArgs, period)
		paymentWhere += " AND i.academic_period_id=?"
		paymentArgs = append(paymentArgs, period)
	}
	if parsePositiveID(program) > 0 {
		invoiceWhere += " AND s.study_program_id=?"
		invoiceArgs = append(invoiceArgs, program)
		paymentWhere += " AND s.study_program_id=?"
		paymentArgs = append(paymentArgs, program)
	}
	from, to := reportPaymentDates(c)
	if from != "" {
		paymentWhere += " AND p.payment_date>=?"
		paymentArgs = append(paymentArgs, from)
	}
	if to != "" {
		paymentWhere += " AND p.payment_date<DATE_ADD(?,INTERVAL 1 DAY)"
		paymentArgs = append(paymentArgs, to)
	}
	return period, program, invoiceArgs, invoiceWhere, paymentWhere, paymentArgs
}

func (h financialReportsHandlers) options(c *gin.Context, query string) ([]financialReportOption, error) {
	rows, err := h.db.QueryContext(c.Request.Context(), query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []financialReportOption{}
	for rows.Next() {
		var o financialReportOption
		if err = rows.Scan(&o.ID, &o.Label); err != nil {
			return nil, err
		}
		result = append(result, o)
	}
	return result, rows.Err()
}

func (h financialReportsHandlers) totals(c *gin.Context, invoiceWhere, paymentWhere string, invoiceArgs, paymentArgs []any) (financialReportTotals, error) {
	var t financialReportTotals
	invoiceFrom := " FROM student_invoices i JOIN students s ON s.id=i.student_id" + invoiceWhere
	q := "SELECT COALESCE(SUM(CASE WHEN i.status NOT IN ('CANCELLED','WAIVED') THEN i.final_amount ELSE 0 END),0),COALESCE(SUM(CASE WHEN i.status NOT IN ('CANCELLED','WAIVED') THEN GREATEST(i.final_amount-i.paid_amount,0) ELSE 0 END),0),COALESCE(SUM(CASE WHEN i.status NOT IN ('CANCELLED','WAIVED') AND i.due_date<CURDATE() THEN GREATEST(i.final_amount-i.paid_amount,0) ELSE 0 END),0),COALESCE(SUM(CASE WHEN i.status NOT IN ('CANCELLED','WAIVED') THEN 1 ELSE 0 END),0),COALESCE(SUM(CASE WHEN i.status NOT IN ('CANCELLED','WAIVED') AND i.due_date<CURDATE() AND i.final_amount>i.paid_amount THEN 1 ELSE 0 END),0)" + invoiceFrom
	if err := h.db.QueryRowContext(c.Request.Context(), q, invoiceArgs...).Scan(&t.Invoices, &t.Outstanding, &t.Overdue, &t.InvoiceCount, &t.OverdueCount); err != nil {
		return t, err
	}
	paymentFrom := " FROM payment_allocations pa JOIN payments p ON p.id=pa.payment_id JOIN student_invoices i ON i.id=pa.student_invoice_id JOIN students s ON s.id=i.student_id" + paymentWhere
	if err := h.db.QueryRowContext(c.Request.Context(), "SELECT COALESCE(SUM(pa.amount),0),COUNT(DISTINCT p.id)"+paymentFrom, paymentArgs...).Scan(&t.Payments, &t.PaymentCount); err != nil {
		return t, err
	}
	return t, nil
}

func (h financialReportsHandlers) rows(c *gin.Context, tab, invoiceWhere, paymentWhere string, invoiceArgs, paymentArgs []any, limit, offset int) ([]financialReportRow, int, error) {
	var q, from string
	args := invoiceArgs
	if tab == "payments" {
		from = " FROM payment_allocations pa JOIN payments p ON p.id=pa.payment_id JOIN student_invoices i ON i.id=pa.student_invoice_id JOIN students s ON s.id=i.student_id JOIN study_programs sp ON sp.id=s.study_program_id LEFT JOIN academic_periods ap ON ap.id=i.academic_period_id" + paymentWhere
		q = "SELECT p.payment_number,s.name,s.nim,sp.code,COALESCE(ap.code,'Tanpa periode'),i.invoice_number,DATE_FORMAT(p.payment_date,'%d/%m/%Y'),p.payment_method,pa.amount,0,0" + from + " ORDER BY p.payment_date DESC,p.id DESC,pa.id DESC"
		args = paymentArgs
	} else {
		from = " FROM student_invoices i JOIN students s ON s.id=i.student_id JOIN study_programs sp ON sp.id=s.study_program_id LEFT JOIN academic_periods ap ON ap.id=i.academic_period_id" + invoiceWhere
		if tab == "overdue" {
			from += " AND i.status NOT IN ('CANCELLED','WAIVED') AND i.due_date<CURDATE() AND i.final_amount>i.paid_amount"
		} else if tab == "receivables" {
			from += " AND i.status NOT IN ('CANCELLED','WAIVED') AND i.final_amount>i.paid_amount"
		}
		q = "SELECT i.invoice_number,s.name,s.nim,sp.code,COALESCE(ap.code,'Tanpa periode'),i.description,DATE_FORMAT(i.due_date,'%d/%m/%Y'),i.status,i.final_amount,i.paid_amount,GREATEST(i.final_amount-i.paid_amount,0)" + from + " ORDER BY i.due_date DESC,i.id DESC"
	}
	var count int
	if err := h.db.QueryRowContext(c.Request.Context(), "SELECT COUNT(*)"+from, args...).Scan(&count); err != nil {
		return nil, 0, err
	}
	if limit > 0 {
		q += " LIMIT ? OFFSET ?"
		args = append(append([]any{}, args...), limit, offset)
	}
	rs, err := h.db.QueryContext(c.Request.Context(), q, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rs.Close()
	out := []financialReportRow{}
	for rs.Next() {
		var x financialReportRow
		var amount, paid, remaining float64
		if err = rs.Scan(&x.Number, &x.Student, &x.NIM, &x.Program, &x.Period, &x.Detail, &x.Date, &x.Status, &amount, &paid, &remaining); err != nil {
			return nil, 0, err
		}
		x.Amount = reportAmount(amount)
		x.Paid = reportAmount(paid)
		x.Remaining = reportAmount(remaining)
		x.AmountValue, x.PaidValue, x.RemainingValue = amount, paid, remaining
		out = append(out, x)
	}
	return out, count, rs.Err()
}

func (h financialReportsHandlers) index(c *gin.Context) {
	p := auth.CurrentPrincipal(c)
	tab := reportTab(c.Query("tab"))
	isPaymentReport := c.FullPath() == "/reports/payments"
	if isPaymentReport {
		tab = "payments"
	} else if tab == "payments" {
		values := c.Request.URL.Query()
		values.Del("tab")
		c.Redirect(http.StatusSeeOther, "/reports/payments?"+values.Encode())
		return
	}
	period, program, invoiceArgs, invoiceWhere, paymentWhere, paymentArgs := h.filters(c)
	dateFrom, dateTo := reportPaymentDates(c)
	totals, err := h.totals(c, invoiceWhere, paymentWhere, invoiceArgs, paymentArgs)
	if err != nil {
		c.AbortWithError(500, err)
		return
	}
	periods, err := h.options(c, "SELECT id,CONCAT(code,' · ',academic_year,' / ',semester) FROM academic_periods ORDER BY start_date DESC")
	if err != nil {
		c.AbortWithError(500, err)
		return
	}
	programs, err := h.options(c, "SELECT id,CONCAT(code,' · ',name) FROM study_programs ORDER BY name")
	if err != nil {
		c.AbortWithError(500, err)
		return
	}
	rows, total := []financialReportRow{}, 0
	pagePath := "/reports/financial"
	if isPaymentReport {
		pagePath = "/reports/payments"
	}
	pagination := newPagination(c, 0, 20, pagePath)
	if tab != "summary" {
		rows, total, err = h.rows(c, tab, invoiceWhere, paymentWhere, invoiceArgs, paymentArgs, 20, 0)
		if err != nil {
			c.AbortWithError(500, err)
			return
		}
		pagination = newPagination(c, total, 20, pagePath)
		if pagination.Offset > 0 {
			rows, total, err = h.rows(c, tab, invoiceWhere, paymentWhere, invoiceArgs, paymentArgs, 20, pagination.Offset)
			if err != nil {
				c.AbortWithError(500, err)
				return
			}
		}
	}
	role := strings.Join(p.Roles, ", ")
	if role == "" {
		role = "Admin Keuangan"
	}
	jakarta, _ := time.LoadLocation("Asia/Jakarta")
	pageTitle, activeMenu := "Laporan Keuangan", "reports"
	if isPaymentReport {
		pageTitle, activeMenu = "Rekap Pembayaran", "reports/payments"
	}
	d := gin.H{"Title": pageTitle, "AppName": h.cfg.Name, "Year": time.Now().Year(), "User": p, "RoleLabel": role, "Initial": firstInitial(p.UserName), "CurrentDate": formatIndonesianDate(time.Now().In(jakarta)), "NavGroups": buildAdminNavigation(p), "ActiveMenu": activeMenu, "Tab": tab, "Period": period, "Program": program, "Periods": periods, "Programs": programs, "Rows": rows, "Totals": totals, "InvoiceTotal": reportAmount(totals.Invoices), "PaymentTotal": reportAmount(totals.Payments), "OutstandingTotal": reportAmount(totals.Outstanding), "OverdueTotal": reportAmount(totals.Overdue), "CanExport": p.HasRole("Super Admin") || p.HasPermission("reports.export")}
	d["DateFrom"], d["DateTo"] = dateFrom, dateTo
	d["IsToday"] = c.Query("date_preset") == "today" && tab == "payments"
	d["PaymentDateNote"] = "Seluruh tanggal pembayaran"
	if dateFrom != "" || dateTo != "" {
		d["PaymentDateNote"] = "Tanggal bayar: " + dateFrom + " s.d. " + dateTo
	}
	applyPagination(d, pagination, total)
	values := url.Values{}
	if period != "" {
		values.Set("academic_period_id", period)
	}
	if program != "" {
		values.Set("study_program_id", program)
	}
	if tab == "payments" {
		if c.Query("date_preset") == "today" {
			values.Set("date_preset", "today")
		} else {
			if dateFrom != "" {
				values.Set("date_from", dateFrom)
			}
			if dateTo != "" {
				values.Set("date_to", dateTo)
			}
		}
	}
	d["FilterQuery"] = values.Encode()
	c.Header("Cache-Control", "no-store")
	if isPaymentReport {
		c.HTML(http.StatusOK, "reports/payments.html", d)
	} else {
		c.HTML(http.StatusOK, "reports/financial.html", d)
	}
}

func (h financialReportsHandlers) export(c *gin.Context) {
	tab := reportTab(c.Query("tab"))
	if c.FullPath() == "/reports/payments/export" {
		tab = "payments"
	} else if tab == "payments" {
		values := c.Request.URL.Query()
		values.Del("tab")
		c.Redirect(http.StatusSeeOther, "/reports/payments/export?"+values.Encode())
		return
	}
	format := c.Query("format")
	_, _, invoiceArgs, invoiceWhere, paymentWhere, paymentArgs := h.filters(c)
	if format != "excel" && format != "pdf" {
		c.AbortWithStatus(400)
		return
	}
	periodLabel, programLabel := h.filterLabels(c)
	dateFrom, dateTo := reportPaymentDates(c)
	dateLabel := "Seluruh tanggal pembayaran"
	if dateFrom != "" || dateTo != "" {
		dateLabel = "Tanggal bayar: " + dateFrom + " s.d. " + dateTo
	}
	totals, err := h.totals(c, invoiceWhere, paymentWhere, invoiceArgs, paymentArgs)
	if err != nil {
		c.AbortWithError(500, err)
		return
	}
	rows := []financialReportRow{}
	if tab != "summary" {
		rows, _, err = h.rows(c, tab, invoiceWhere, paymentWhere, invoiceArgs, paymentArgs, 0, 0)
		if err != nil {
			c.AbortWithError(500, err)
			return
		}
	}
	if format == "pdf" {
		identity, identityErr := loadCampusIdentity(c, h.db)
		if identityErr != nil {
			c.AbortWithError(500, identityErr)
			return
		}
		c.Header("Content-Disposition", fmt.Sprintf("inline; filename=laporan-%s.html", tab))
		c.HTML(200, "reports/print.html", gin.H{"Tab": tab, "ReportTitle": reportTitle(tab), "Rows": rows, "RowCount": len(rows), "Totals": totals, "Identity": identity, "InvoiceTotal": reportAmount(totals.Invoices), "PaymentTotal": reportAmount(totals.Payments), "OutstandingTotal": reportAmount(totals.Outstanding), "OverdueTotal": reportAmount(totals.Overdue), "PeriodLabel": periodLabel, "ProgramLabel": programLabel, "PaymentDateNote": dateLabel, "PrintedAt": time.Now().Format("02/01/2006 15:04")})
		return
	}
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=laporan-keuangan-%s.csv", tab))
	c.Writer.Write([]byte{0xEF, 0xBB, 0xBF})
	w := csv.NewWriter(c.Writer)
	w.Comma = ';'
	w.Write([]string{reportTitle(tab)})
	w.Write([]string{"Periode akademik", periodLabel, "Program studi", programLabel})
	if tab == "payments" {
		w.Write([]string{"Tanggal pembayaran", dateLabel})
	}
	if tab == "summary" {
		w.Write([]string{"Indikator", "Jumlah", "Nominal (Rp)"})
		w.Write([]string{"Tagihan", strconv.Itoa(totals.InvoiceCount), strconv.FormatFloat(totals.Invoices, 'f', 2, 64)})
		w.Write([]string{"Pembayaran terverifikasi", strconv.Itoa(totals.PaymentCount), strconv.FormatFloat(totals.Payments, 'f', 2, 64)})
		w.Write([]string{"Piutang", "", strconv.FormatFloat(totals.Outstanding, 'f', 2, 64)})
		w.Write([]string{"Tunggakan", strconv.Itoa(totals.OverdueCount), strconv.FormatFloat(totals.Overdue, 'f', 2, 64)})
	} else {
		if tab == "payments" {
			w.Write([]string{"Nomor Pembayaran", "Mahasiswa", "NIM", "Program Studi", "Periode", "Nomor Tagihan", "Tanggal Bayar", "Metode", "Nominal Alokasi (Rp)"})
			for _, r := range rows {
				w.Write([]string{r.Number, r.Student, r.NIM, r.Program, r.Period, r.Detail, r.Date, r.Status, strconv.FormatFloat(r.AmountValue, 'f', 2, 64)})
			}
		} else {
			w.Write([]string{"Nomor Tagihan", "Mahasiswa", "NIM", "Program Studi", "Periode", "Keterangan", "Jatuh Tempo", "Status", "Nominal (Rp)", "Dibayar (Rp)", "Sisa (Rp)"})
			for _, r := range rows {
				w.Write([]string{r.Number, r.Student, r.NIM, r.Program, r.Period, r.Detail, r.Date, r.Status, strconv.FormatFloat(r.AmountValue, 'f', 2, 64), strconv.FormatFloat(r.PaidValue, 'f', 2, 64), strconv.FormatFloat(r.RemainingValue, 'f', 2, 64)})
			}
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		c.Error(err)
	}
}
