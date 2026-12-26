package httpapi

import (
	"database/sql"
	"net/http"
)

func NewRouter(db *sql.DB) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /test.html", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, "test.html")
	})
	mux.HandleFunc("/register", registerHandler(db))
	mux.HandleFunc("/login", loginHandler(db))
	mux.HandleFunc("/me", meHandler(db))
	mux.HandleFunc("/health", healthHandler)
	mux.HandleFunc("/activities", activitiesHandler(db))
	mux.HandleFunc("/activities/", activityDetailHandler(db))

	return mux
}
