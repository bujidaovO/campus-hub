package main

import (
	"campus_hub/internal/database"
	"campus_hub/internal/httpapi"
	"log"
	"net/http"
)

func main() {
	db, err := database.Connect()
	if err != nil {
		log.Fatal("connect database: ", err)
	}
	defer db.Close()

	http.ListenAndServe(":8080", httpapi.NewRouter(db))
}
