package httpserver

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"siato-spc/internal/auth"
	"siato-spc/internal/config"
)

type campusIdentityHandlers struct {
	cfg config.Config
	db  *sql.DB
}
type campusIdentity struct {
	Name, UnitName, Address, Email, Phone string
	HasLogo                               bool
}

func loadCampusIdentity(c *gin.Context, db *sql.DB) (campusIdentity, error) {
	x := campusIdentity{Name: "Nama Universitas", UnitName: "Administrasi Keuangan Mahasiswa", Email: "keuangan.mahasiswa@universitas.ac.id"}
	var hasLogo int
	err := db.QueryRowContext(c.Request.Context(), `SELECT name,unit_name,address,email,phone,IF(logo IS NULL,0,1) FROM campus_identity WHERE id=1`).Scan(&x.Name, &x.UnitName, &x.Address, &x.Email, &x.Phone, &hasLogo)
	if errors.Is(err, sql.ErrNoRows) {
		return x, nil
	}
	x.HasLogo = hasLogo == 1
	return x, err
}

func (h campusIdentityHandlers) index(c *gin.Context) {
	x, err := loadCampusIdentity(c, h.db)
	if err != nil {
		c.AbortWithError(500, err)
		return
	}
	h.render(c, 200, x, "")
}

func (h campusIdentityHandlers) render(c *gin.Context, status int, x campusIdentity, message string) {
	p := auth.CurrentPrincipal(c)
	role := strings.Join(p.Roles, ", ")
	if role == "" {
		role = "Admin Keuangan"
	}
	jakarta, _ := time.LoadLocation("Asia/Jakarta")
	c.Header("Cache-Control", "no-store")
	c.HTML(status, "settings/campus.html", gin.H{"Title": "Identitas Kampus", "AppName": h.cfg.Name, "Year": time.Now().Year(), "User": p, "RoleLabel": role, "Initial": firstInitial(p.UserName), "CurrentDate": formatIndonesianDate(time.Now().In(jakarta)), "NavGroups": buildAdminNavigation(p), "ActiveMenu": "settings/campus", "Identity": x, "Error": message, "Saved": c.Query("saved") == "1", "CanUpdate": p.HasRole("Super Admin") || p.HasPermission("settings.update")})
}

func (h campusIdentityHandlers) update(c *gin.Context) {
	p := auth.CurrentPrincipal(c)
	if !validSessionCSRF(p, c.PostForm("csrf_token")) {
		c.AbortWithStatus(403)
		return
	}
	existing, err := loadCampusIdentity(c, h.db)
	if err != nil {
		c.AbortWithError(500, err)
		return
	}
	x := campusIdentity{Name: strings.TrimSpace(c.PostForm("name")), UnitName: strings.TrimSpace(c.PostForm("unit_name")), Address: strings.TrimSpace(c.PostForm("address")), Email: strings.TrimSpace(c.PostForm("email")), Phone: strings.TrimSpace(c.PostForm("phone")), HasLogo: existing.HasLogo}
	if x.Name == "" || len(x.Name) > 150 || x.UnitName == "" || len(x.UnitName) > 150 || len(x.Address) > 500 || len(x.Phone) > 50 || len(x.Email) > 150 {
		h.render(c, 422, x, "Nama kampus dan unit wajib diisi; periksa panjang teks.")
		return
	}
	if x.Email != "" {
		if _, err = mail.ParseAddress(x.Email); err != nil {
			h.render(c, 422, x, "Alamat email tidak valid.")
			return
		}
	}
	var logo []byte
	var mime string
	file, header, err := c.Request.FormFile("logo")
	if err == nil {
		defer file.Close()
		if header.Size > 1024*1024 {
			h.render(c, 422, x, "Logo maksimal 1 MB.")
			return
		}
		logo, err = io.ReadAll(io.LimitReader(file, 1024*1024+1))
		if err != nil || len(logo) > 1024*1024 {
			h.render(c, 422, x, "Logo maksimal 1 MB.")
			return
		}
		mime = http.DetectContentType(logo)
		if mime != "image/png" && mime != "image/jpeg" && mime != "image/webp" {
			h.render(c, 422, x, "Logo harus berupa PNG, JPG, atau WebP.")
			return
		}
	}
	if err != nil && !errors.Is(err, http.ErrMissingFile) {
		h.render(c, 422, x, "Gagal membaca berkas logo.")
		return
	}
	var logoValue, mimeValue any
	if len(logo) > 0 {
		logoValue = logo
		mimeValue = mime
	}
	var query string
	var args []any
	if len(logo) > 0 || c.PostForm("remove_logo") == "1" {
		query = `INSERT INTO campus_identity(id,name,unit_name,address,email,phone,logo,logo_mime,updated_at) VALUES(1,?,?,?,?,?,?,?,UTC_TIMESTAMP(6)) ON DUPLICATE KEY UPDATE name=VALUES(name),unit_name=VALUES(unit_name),address=VALUES(address),email=VALUES(email),phone=VALUES(phone),logo=VALUES(logo),logo_mime=VALUES(logo_mime),updated_at=VALUES(updated_at)`
		args = []any{x.Name, x.UnitName, x.Address, x.Email, x.Phone, logoValue, mimeValue}
	} else {
		query = `INSERT INTO campus_identity(id,name,unit_name,address,email,phone,updated_at) VALUES(1,?,?,?,?,?,UTC_TIMESTAMP(6)) ON DUPLICATE KEY UPDATE name=VALUES(name),unit_name=VALUES(unit_name),address=VALUES(address),email=VALUES(email),phone=VALUES(phone),updated_at=VALUES(updated_at)`
		args = []any{x.Name, x.UnitName, x.Address, x.Email, x.Phone}
	}
	if _, err = h.db.ExecContext(c.Request.Context(), query, args...); err != nil {
		c.AbortWithError(500, fmt.Errorf("menyimpan identitas kampus: %w", err))
		return
	}
	c.Redirect(303, "/settings/campus?saved=1")
}

func (h campusIdentityHandlers) logo(c *gin.Context) {
	var b []byte
	var mime string
	err := h.db.QueryRowContext(c.Request.Context(), `SELECT logo,logo_mime FROM campus_identity WHERE id=1 AND logo IS NOT NULL`).Scan(&b, &mime)
	if err != nil || len(b) == 0 {
		c.AbortWithStatus(404)
		return
	}
	if mime != "image/png" && mime != "image/jpeg" && mime != "image/webp" {
		c.AbortWithStatus(404)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.DataFromReader(200, int64(len(b)), mime, bytes.NewReader(b), nil)
}
