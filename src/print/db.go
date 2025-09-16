package main

import (
	"database/sql"
	"fmt"
	"log"
	"math/rand"
	"strings"
	"time"

	_ "github.com/lib/pq"
)

var db *sql.DB

func connectDB(dsn string) {
	var err error
	db, err = sql.Open("postgres", dsn)
	// This is to ensure that old connections are reset (to mitigate "broken pipe") and to prevent to many open connections (less overload):
	db.SetConnMaxLifetime(30 * time.Minute) // rotate conns before infra kills them
	db.SetConnMaxIdleTime(5 * time.Minute)  // close idle conns early
	db.SetMaxOpenConns(50)
	db.SetMaxIdleConns(25)

	if err != nil {
		log.Fatal(err)
	}

	if err := db.Ping(); err != nil {
		log.Fatal(err)
	}
}

func genPIN() int {
	const max = 999999
	const min = 100000
	rand.Seed(time.Now().Unix())
	return rand.Intn(max-min) + min
}

func saveJob(j *Job) (err error) {
	duplex := "simplex"
	switch j.Duplex {
	case duplexLong:
		duplex = "long"
	case duplexShort:
		duplex = "short"
	}

	for {
		j.PIN = genPIN()
		error := ""
		if j.Err != nil {
			error = j.Err.Error()
		}
		filename := strings.Split(j.File, "/")
		for attempt := 1; attempt <= 3; attempt++ {
			_, err = db.Exec(
				"INSERT INTO job (file_id, pin, ip_address, bw, cyan, magenta, yellow, key, duplex, format, pages, sheets, price, copies, rotated, date, error) "+
					"VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17)",
				filename[len(filename)-1], j.PIN, j.IP, j.BW, j.CMYK.Cyan, j.CMYK.Magenta, j.CMYK.Yellow, j.CMYK.Key, duplex, j.Format, j.Pages, j.Sheets, j.Price, j.Copies, j.Rotated, j.Created, error,
			)
			if err == nil { // No error
				return nil
			}

			// error
			fmt.Println("Save Job error:", err.Error())

			// Try again 3 times in case of broken pipe
    		if strings.Contains(err.Error(), "broken pipe") { // This is the explicit error that happened when trying to upload a PDF (specific journalctl message: "gutenberg print[577253]: Save Job error: write tcp 127.0.0.1:49830->127.0.0.1:5432: write: broken pipe")
				log.Printf("Transient DB error (broken pipe): %v (attempt %d)", err, attempt)
				time.Sleep(time.Second * time.Duration(attempt)) // backoff
				continue
			}
			// If by chance key is a duplicate, just try again
			if strings.Contains(err.Error(), "duplicate key value violates unique constraint") {
				break
			}
			// Else return the error
	        return err
		}
	}
}
