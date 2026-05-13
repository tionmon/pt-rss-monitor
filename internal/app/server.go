package app

import (
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"pt-rss-monitor/internal/config"
	"pt-rss-monitor/internal/service"
	"pt-rss-monitor/internal/store"
)

type Server struct {
	cfg          config.Config
	store        *store.Store
	integrations *service.IntegrationService
	core         *service.CoreService
	scheduler    *service.Scheduler
	mux          *http.ServeMux
	static       http.Handler
	sessionKey   []byte
}

func New(cfg config.Config, st *store.Store) (*Server, error) {
	integrations := service.NewIntegrationService(st)
	core := service.NewCoreService(st, integrations)
	scheduler := service.NewScheduler(st, core, integrations)

	secret := cfg.SessionSecret
	if secret == "" {
		secret = st.GetSetting("auth_passkey", "pt-rss-monitor-go")
	}

	server := &Server{
		cfg:          cfg,
		store:        st,
		integrations: integrations,
		core:         core,
		scheduler:    scheduler,
		mux:          http.NewServeMux(),
		static:       http.FileServer(http.Dir(cfg.StaticDir)),
		sessionKey:   []byte(secret),
	}
	server.registerRoutes()
	server.scheduler.Start()
	return server, nil
}

func (s *Server) Close() error {
	s.scheduler.Stop()
	return nil
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if s.isOpenPath(r.URL.Path) {
		s.mux.ServeHTTP(w, r)
		return
	}

	if _, ok := s.currentUser(r); !ok {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			s.writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "unauthorized"})
			return
		}
		http.Redirect(w, r, "/login", http.StatusFound)
		return
	}

	s.mux.ServeHTTP(w, r)
}

func (s *Server) registerRoutes() {
	s.mux.HandleFunc("/", s.handleIndex)
	s.mux.HandleFunc("/login", s.handleLoginPage)
	s.mux.Handle("/css/", s.static)
	s.mux.Handle("/js/", s.static)
	s.mux.Handle("/favicon.ico", s.static)

	s.mux.HandleFunc("/api/auth/login", s.handleAuthLogin)
	s.mux.HandleFunc("/api/auth/logout", s.handleAuthLogout)

	s.mux.HandleFunc("/api/dashboard", s.handleDashboard)
	s.mux.HandleFunc("/api/rss-sources", s.handleRSSSources)
	s.mux.HandleFunc("/api/rss-sources/", s.handleRSSSourceByID)
	s.mux.HandleFunc("/api/rss-sources/refresh-all", s.handleRefreshAllSources)
	s.mux.HandleFunc("/api/torrents", s.handleTorrents)
	s.mux.HandleFunc("/api/torrents/", s.handleTorrentByID)
	s.mux.HandleFunc("/api/torrents/identify-all", s.handleIdentifyAll)
	s.mux.HandleFunc("/api/torrents/batch-download", s.handleBatchDownload)
	s.mux.HandleFunc("/api/torrents/batch-delete", s.handleBatchDelete)
	s.mux.HandleFunc("/api/rules", s.handleRules)
	s.mux.HandleFunc("/api/rules/", s.handleRuleByID)
	s.mux.HandleFunc("/api/rules/check", s.handleRulesCheck)
	s.mux.HandleFunc("/api/settings", s.handleSettings)
	s.mux.HandleFunc("/api/settings/regenerate-passkey", s.handleRegeneratePasskey)
	s.mux.HandleFunc("/api/settings/test-tmdb", s.handleTestTMDB)
	s.mux.HandleFunc("/api/settings/test-qb", s.handleTestQB)
	s.mux.HandleFunc("/api/qb-clients", s.handleQBClients)
	s.mux.HandleFunc("/api/qb-clients/", s.handleQBClientByID)
	s.mux.HandleFunc("/api/tmdb/search", s.handleTMDBSearch)
	s.mux.HandleFunc("/api/tmdb/tv/", s.handleTMDBTVDetails)
	s.mux.HandleFunc("/api/subscriptions", s.handleSubscriptions)
	s.mux.HandleFunc("/api/subscriptions/", s.handleSubscriptionByID)
	s.mux.HandleFunc("/api/subscriptions/check", s.handleSubscriptionsCheck)
	s.mux.HandleFunc("/api/identify-rules", s.handleIdentifyRules)
	s.mux.HandleFunc("/api/identify-rules/", s.handleIdentifyRuleByID)
	s.mux.HandleFunc("/api/config/export", s.handleConfigExport)
	s.mux.HandleFunc("/api/config/import", s.handleConfigImport)
	s.mux.HandleFunc("/api/config/webdav-test", s.handleWebDAVTest)
	s.mux.HandleFunc("/api/config/webdav-backup", s.handleWebDAVBackup)
	s.mux.HandleFunc("/api/config/webdav-import", s.handleWebDAVImport)
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	http.ServeFile(w, r, filepath.Join(s.cfg.StaticDir, "index.html"))
}

func (s *Server) handleLoginPage(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.currentUser(r); ok {
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}
	http.ServeFile(w, r, filepath.Join(s.cfg.StaticDir, "login.html"))
}

func (s *Server) handleAuthLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.methodNotAllowed(w)
		return
	}

	var payload map[string]any
	if err := s.decodeJSON(r, &payload); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid request body"})
		return
	}

	method := store.AsString(payload["method"])
	switch method {
	case "", "password":
		username := store.AsString(payload["username"])
		password := store.AsString(payload["password"])
		expectedUser := s.store.GetSetting("auth_username", "admin")
		expectedHash := s.store.GetSetting("auth_password_hash", "")
		if username != expectedUser || sha256Hex(password) != expectedHash {
			s.writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "invalid username or password"})
			return
		}
		s.setSession(w, username)
		s.writeJSON(w, http.StatusOK, map[string]any{"message": "login successful"})
	case "passkey":
		passkey := store.AsString(payload["passkey"])
		expected := s.store.GetSetting("auth_passkey", "")
		if passkey == "" || passkey != expected {
			s.writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "invalid passkey"})
			return
		}
		s.setSession(w, "passkey")
		s.writeJSON(w, http.StatusOK, map[string]any{"message": "login successful"})
	default:
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"error": "unsupported login method"})
	}
}

func (s *Server) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.methodNotAllowed(w)
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     "pt_session",
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		MaxAge:   -1,
	})
	s.writeJSON(w, http.StatusOK, map[string]any{"message": "logged out"})
}

func (s *Server) isOpenPath(path string) bool {
	openPrefixes := []string{"/login", "/api/auth/login", "/css/", "/js/", "/favicon.ico"}
	for _, prefix := range openPrefixes {
		if strings.HasPrefix(path, prefix) {
			return true
		}
	}
	for _, suffix := range []string{".css", ".js", ".png", ".jpg", ".ico", ".woff", ".woff2"} {
		if strings.HasSuffix(path, suffix) {
			return true
		}
	}
	return false
}

func (s *Server) setSession(w http.ResponseWriter, username string) {
	expiry := time.Now().Add(7 * 24 * time.Hour).Unix()
	payload := fmt.Sprintf("%s|%d", username, expiry)
	sig := s.sign(payload)
	token := base64.RawURLEncoding.EncodeToString([]byte(payload + "|" + sig))
	http.SetCookie(w, &http.Cookie{
		Name:     "pt_session",
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Expires:  time.Unix(expiry, 0),
	})
}

func (s *Server) currentUser(r *http.Request) (string, bool) {
	cookie, err := r.Cookie("pt_session")
	if err != nil || cookie.Value == "" {
		return "", false
	}
	raw, err := base64.RawURLEncoding.DecodeString(cookie.Value)
	if err != nil {
		return "", false
	}
	parts := strings.Split(string(raw), "|")
	if len(parts) != 3 {
		return "", false
	}
	payload := parts[0] + "|" + parts[1]
	if !hmac.Equal([]byte(parts[2]), []byte(s.sign(payload))) {
		return "", false
	}
	expiry, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || time.Now().Unix() > expiry {
		return "", false
	}
	return parts[0], true
}

func (s *Server) sign(payload string) string {
	h := hmac.New(sha256.New, s.sessionKey)
	h.Write([]byte(payload))
	return hex.EncodeToString(h.Sum(nil))
}

func (s *Server) decodeJSON(r *http.Request, dst any) error {
	defer r.Body.Close()
	decoder := json.NewDecoder(io.LimitReader(r.Body, 4<<20))
	return decoder.Decode(dst)
}

func (s *Server) writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func (s *Server) methodNotAllowed(w http.ResponseWriter) {
	s.writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
}

func pathInt(path, prefix string) (int, bool) {
	if !strings.HasPrefix(path, prefix) {
		return 0, false
	}
	value := strings.TrimPrefix(path, prefix)
	value = strings.Trim(value, "/")
	if value == "" {
		return 0, false
	}
	if idx := strings.IndexByte(value, '/'); idx >= 0 {
		value = value[:idx]
	}
	id, err := strconv.Atoi(value)
	if err != nil {
		return 0, false
	}
	return id, true
}

func readMultipartJSON(file *multipart.FileHeader) (map[string]any, error) {
	src, err := file.Open()
	if err != nil {
		return nil, err
	}
	defer src.Close()

	var data map[string]any
	if err := json.NewDecoder(src).Decode(&data); err != nil {
		return nil, err
	}
	return data, nil
}

func sha256Hex(input string) string {
	sum := sha256.Sum256([]byte(input))
	return hex.EncodeToString(sum[:])
}

func mustRow(row map[string]any) (map[string]any, error) {
	if row == nil {
		return nil, sql.ErrNoRows
	}
	return row, nil
}

func loadJSONFile(path string) (map[string]any, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var data map[string]any
	if err := json.Unmarshal(raw, &data); err != nil {
		return nil, err
	}
	return data, nil
}

func requireRow(row map[string]any, message string) error {
	if row == nil {
		return errors.New(message)
	}
	return nil
}

func logErr(context string, err error) {
	if err != nil {
		log.Printf("%s: %v", context, err)
	}
}
