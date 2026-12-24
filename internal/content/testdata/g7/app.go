package a

import (
	"crypto/tls"
	"database/sql"
	"fmt"
	"net/http"

	"github.com/golang-jwt/jwt/v5"
	"github.com/rs/cors"
)

const apiKey = "sk_live_abcdef1234567890"
const dbPassword = "hunter22"
const emptyPassword = ""

func handler(db *sql.DB, name string, w http.ResponseWriter, r *http.Request) {
	_ = &tls.Config{InsecureSkipVerify: true}
	cfg := &tls.Config{}
	cfg.InsecureSkipVerify = true
	_ = &tls.Config{InsecureSkipVerify: false}
	jwt.Parse(name, nil)
	jwt.Parse(name, nil, jwt.WithValidMethods([]string{"RS256"}))
	jwt.ParseWithClaims(name, nil, nil)
	cors.New(cors.Options{AllowedOrigins: []string{"*"}, AllowCredentials: true})
	cors.New(cors.Options{AllowedOrigins: []string{"https://a.example"}, AllowCredentials: true})
	http.SetCookie(w, &http.Cookie{Name: "s", Secure: false, HttpOnly: true})
	c := &http.Cookie{}
	c.HttpOnly = false
	db.Query("SELECT * FROM users WHERE name = '" + name + "'")
	db.Query(fmt.Sprintf("DELETE FROM users WHERE id = %s", name))
	db.Query("SELECT * FROM users WHERE name = $1", name)
	msg := "select a file to upload: " + name
	token := "ghp_abcdefghijklmnopqrstuvwxyz0123456789"
	secret := "s3cr3t-value"
	note := "password = hunter2 is only text"
	// InsecureSkipVerify: true in a comment does not fire
	_ = &Config{Password: "hunter22"}
	_, _, _, _ = msg, token, secret, note
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Credentials", "true")
}

func strict(w http.ResponseWriter) {
	w.Header().Set("Access-Control-Allow-Origin", "https://a.example")
	w.Header().Set("Access-Control-Allow-Credentials", "true")
}
