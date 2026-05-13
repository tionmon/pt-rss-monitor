package app

import (
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"pt-rss-monitor/internal/service"
	"pt-rss-monitor/internal/store"
)

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.methodNotAllowed(w)
		return
	}

	stats := map[string]any{
		"rss_count":          s.scalarInt(`SELECT COUNT(*) FROM rss_sources`),
		"torrent_count":      s.scalarInt(`SELECT COUNT(*) FROM torrents`),
		"identified_count":   s.scalarInt(`SELECT COUNT(*) FROM torrents WHERE tmdb_id IS NOT NULL`),
		"unidentified_count": s.scalarInt(`SELECT COUNT(*) FROM torrents WHERE tmdb_id IS NULL AND parsed_name != ''`),
		"downloaded_count":   s.scalarInt(`SELECT COUNT(*) FROM torrents WHERE status = 'downloaded'`),
		"rule_count":         s.scalarInt(`SELECT COUNT(*) FROM download_rules`),
		"subscription_count": s.scalarInt(`SELECT COUNT(*) FROM subscriptions`),
	}

	subs, _ := s.store.QueryMaps(`
		SELECT id, tmdb_id, tmdb_type, title, original_title, poster_url, rating, year, enabled,
		       downloaded_count, resolution_filter, season_filter, created_at
		FROM subscriptions
		ORDER BY created_at DESC
		LIMIT 8
	`)
	stats["subscriptions"] = fallbackRows(subs)

	recentDownloads, _ := s.store.QueryMaps(`
		SELECT title, parsed_name, poster_url, rating, site_name, media_type, season, episode, updated_at
		FROM torrents
		WHERE status = 'downloaded'
		ORDER BY updated_at DESC
		LIMIT 8
	`)
	stats["recent_downloads"] = fallbackRows(recentDownloads)

	recent, _ := s.store.QueryMaps(`
		SELECT title, parsed_name, poster_url, rating, status, site_name, media_type, created_at
		FROM torrents
		ORDER BY created_at DESC
		LIMIT 5
	`)
	stats["recent"] = fallbackRows(recent)

	s.writeJSON(w, http.StatusOK, stats)
}

func (s *Server) handleRSSSources(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		rows, err := s.store.QueryMaps(`SELECT * FROM rss_sources ORDER BY created_at DESC`)
		if err != nil {
			s.writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		s.writeJSON(w, http.StatusOK, rows)
	case http.MethodPost:
		var payload map[string]any
		if err := s.decodeJSON(r, &payload); err != nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid request body"})
			return
		}

		name := strings.TrimSpace(store.AsString(payload["name"]))
		urlValue := strings.TrimSpace(store.AsString(payload["url"]))
		siteName := strings.TrimSpace(store.AsString(payload["site_name"]))
		if name == "" || urlValue == "" {
			s.writeJSON(w, http.StatusBadRequest, map[string]any{"error": "name and url are required"})
			return
		}

		res, err := s.store.ExecResult(`
			INSERT INTO rss_sources (name, url, site_name, refresh_interval)
			VALUES (?, ?, ?, ?)
		`, name, urlValue, siteName, store.AsInt(payload["refresh_interval"]))
		if err != nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]any{"error": "create source failed: " + err.Error()})
			return
		}

		id, _ := res.LastInsertId()
		s.scheduler.ReloadSourceJobs()
		s.writeJSON(w, http.StatusOK, map[string]any{"id": id, "message": "source created"})
	default:
		s.methodNotAllowed(w)
	}
}

func (s *Server) handleRSSSourceByID(w http.ResponseWriter, r *http.Request) {
	sourceID, ok := pathInt(r.URL.Path, "/api/rss-sources/")
	if !ok {
		s.writeJSON(w, http.StatusNotFound, map[string]any{"error": "not found"})
		return
	}

	switch {
	case strings.HasSuffix(r.URL.Path, "/refresh"):
		if r.Method != http.MethodPost {
			s.methodNotAllowed(w)
			return
		}

		newCount, total, err := s.core.FetchAndParse(sourceID)
		if err != nil {
			s.writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		if s.store.GetSetting("auto_identify", "1") == "1" && newCount > 0 {
			_, _ = s.core.IdentifyTorrents(newCount + 5)
			_, _ = s.core.CheckRules()
			_, _ = s.core.CheckSubscriptions()
		}

		s.writeJSON(w, http.StatusOK, map[string]any{
			"message":   fmt.Sprintf("refresh completed: %d new torrents, %d total items", newCount, total),
			"new_count": newCount,
			"total":     total,
		})
	case r.Method == http.MethodPut:
		var payload map[string]any
		if err := s.decodeJSON(r, &payload); err != nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid request body"})
			return
		}

		fields := []string{}
		args := []any{}
		for _, key := range []string{"name", "url", "site_name", "enabled", "refresh_interval"} {
			if _, exists := payload[key]; exists {
				fields = append(fields, key+" = ?")
				args = append(args, payload[key])
			}
		}
		if len(fields) > 0 {
			args = append(args, sourceID)
			if err := s.store.Exec(`UPDATE rss_sources SET `+strings.Join(fields, ", ")+`, updated_at = datetime('now') WHERE id = ?`, args...); err != nil {
				s.writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
				return
			}
		}
		s.scheduler.ReloadSourceJobs()
		s.writeJSON(w, http.StatusOK, map[string]any{"message": "source updated"})
	case r.Method == http.MethodDelete:
		if err := s.store.Exec(`DELETE FROM rss_sources WHERE id = ?`, sourceID); err != nil {
			s.writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		s.scheduler.ReloadSourceJobs()
		s.writeJSON(w, http.StatusOK, map[string]any{"message": "source deleted"})
	default:
		s.methodNotAllowed(w)
	}
}

func (s *Server) handleRefreshAllSources(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.methodNotAllowed(w)
		return
	}

	totalNew, err := s.core.RefreshAllSources()
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"message": fmt.Sprintf("refresh completed: %d new torrents", totalNew), "new_count": totalNew})
}

func (s *Server) handleTorrents(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.methodNotAllowed(w)
		return
	}

	page := intQuery(r, "page", 1)
	perPage := intQuery(r, "per_page", 24)
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	mediaType := strings.TrimSpace(r.URL.Query().Get("media_type"))
	search := strings.TrimSpace(r.URL.Query().Get("search"))
	site := strings.TrimSpace(r.URL.Query().Get("site"))

	where := []string{}
	args := []any{}
	if status != "" {
		where = append(where, "status = ?")
		args = append(args, status)
	}
	if mediaType != "" {
		where = append(where, "media_type = ?")
		args = append(args, mediaType)
	}
	if search != "" {
		where = append(where, "(title LIKE ? OR parsed_name LIKE ? OR original_title LIKE ?)")
		like := "%" + search + "%"
		args = append(args, like, like, like)
	}
	if site != "" {
		where = append(where, "site_name LIKE ?")
		args = append(args, "%"+site+"%")
	}

	whereSQL := ""
	if len(where) > 0 {
		whereSQL = " WHERE " + strings.Join(where, " AND ")
	}

	total := s.scalarIntArgs(`SELECT COUNT(*) FROM torrents`+whereSQL, args...)
	offset := (page - 1) * perPage
	rows, err := s.store.QueryMaps(`SELECT * FROM torrents`+whereSQL+` ORDER BY created_at DESC LIMIT ? OFFSET ?`, append(args, perPage, offset)...)
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	for _, row := range rows {
		row["size_formatted"] = service.FormatSize(int64(store.AsInt(row["size"])))
	}

	s.writeJSON(w, http.StatusOK, map[string]any{
		"items":    rows,
		"total":    total,
		"page":     page,
		"per_page": perPage,
		"pages":    pages(total, perPage),
	})
}

func (s *Server) handleTorrentByID(w http.ResponseWriter, r *http.Request) {
	torrentID, ok := pathInt(r.URL.Path, "/api/torrents/")
	if !ok {
		s.writeJSON(w, http.StatusNotFound, map[string]any{"error": "not found"})
		return
	}

	switch {
	case strings.HasSuffix(r.URL.Path, "/download"):
		if r.Method != http.MethodPost {
			s.methodNotAllowed(w)
			return
		}
		var payload map[string]any
		_ = s.decodeJSON(r, &payload)
		ok, msg, err := s.core.DownloadTorrentByID(torrentID, store.AsString(payload["save_path"]), store.AsString(payload["category"]))
		if err != nil {
			s.writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"success": ok, "message": msg})
	case strings.HasSuffix(r.URL.Path, "/identify"):
		if r.Method != http.MethodPost {
			s.methodNotAllowed(w)
			return
		}
		var payload map[string]any
		_ = s.decodeJSON(r, &payload)
		result, err := s.core.IdentifySingle(torrentID, store.AsString(payload["name"]), store.AsInt(payload["year"]), store.AsString(payload["media_type"]))
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				s.writeJSON(w, http.StatusNotFound, map[string]any{"error": "torrent not found"})
				return
			}
			s.writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		s.writeJSON(w, http.StatusOK, result)
	case strings.HasSuffix(r.URL.Path, "/subscribe-data"):
		if r.Method != http.MethodGet {
			s.methodNotAllowed(w)
			return
		}
		row, err := s.store.QueryMap(`SELECT * FROM torrents WHERE id = ?`, torrentID)
		if err != nil {
			s.writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		if row == nil || store.AsInt(row["tmdb_id"]) == 0 {
			s.writeJSON(w, http.StatusNotFound, map[string]any{"error": "torrent not identified"})
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{
			"tmdb_id":        store.AsInt(row["tmdb_id"]),
			"tmdb_type":      firstNonEmpty(store.AsString(row["tmdb_type"]), store.AsString(row["media_type"])),
			"title":          firstNonEmpty(store.AsString(row["parsed_name"]), store.AsString(row["title"])),
			"original_title": store.AsString(row["original_title"]),
			"poster_url":     store.AsString(row["poster_url"]),
			"backdrop_url":   store.AsString(row["backdrop_url"]),
			"rating":         store.AsFloat(row["rating"]),
			"overview":       store.AsString(row["overview"]),
			"year":           store.AsInt(row["year"]),
		})
	case r.Method == http.MethodGet:
		row, err := s.store.QueryMap(`SELECT * FROM torrents WHERE id = ?`, torrentID)
		if err != nil {
			s.writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		if row == nil {
			s.writeJSON(w, http.StatusNotFound, map[string]any{"error": "torrent not found"})
			return
		}
		row["size_formatted"] = service.FormatSize(int64(store.AsInt(row["size"])))
		s.writeJSON(w, http.StatusOK, row)
	case r.Method == http.MethodDelete:
		if err := s.store.Exec(`DELETE FROM torrents WHERE id = ?`, torrentID); err != nil {
			s.writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"message": "torrent deleted"})
	default:
		s.methodNotAllowed(w)
	}
}

func (s *Server) handleIdentifyAll(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.methodNotAllowed(w)
		return
	}
	count, err := s.core.IdentifyTorrents(0)
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"message": fmt.Sprintf("identify completed: %d matched", count), "count": count})
}

func (s *Server) handleBatchDownload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.methodNotAllowed(w)
		return
	}
	var payload map[string]any
	if err := s.decodeJSON(r, &payload); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid request body"})
		return
	}
	ids := anyIDs(payload["ids"])
	if len(ids) == 0 {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"error": "no torrent ids provided"})
		return
	}
	successCount := 0
	for _, id := range ids {
		ok, _, err := s.core.DownloadTorrentByID(id, "", "")
		if err == nil && ok {
			successCount++
		}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"message": fmt.Sprintf("batch download completed: %d/%d", successCount, len(ids)), "count": successCount})
}

func (s *Server) handleBatchDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.methodNotAllowed(w)
		return
	}
	var payload map[string]any
	if err := s.decodeJSON(r, &payload); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid request body"})
		return
	}
	ids := anyIDs(payload["ids"])
	if len(ids) == 0 {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"error": "no torrent ids provided"})
		return
	}
	stmt, args := buildInDelete(`DELETE FROM torrents WHERE id IN (?)`, ids)
	if err := s.store.Exec(stmt, args...); err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"message": fmt.Sprintf("deleted %d torrents", len(ids))})
}

func (s *Server) handleRules(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		rows, err := s.store.QueryMaps(`SELECT * FROM download_rules ORDER BY created_at DESC`)
		if err != nil {
			s.writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		s.writeJSON(w, http.StatusOK, rows)
	case http.MethodPost:
		var payload map[string]any
		if err := s.decodeJSON(r, &payload); err != nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid request body"})
			return
		}
		name := strings.TrimSpace(store.AsString(payload["name"]))
		if name == "" {
			s.writeJSON(w, http.StatusBadRequest, map[string]any{"error": "rule name is required"})
			return
		}
		res, err := s.store.ExecResult(`
			INSERT INTO download_rules (
				name, keyword, category_filter, min_rating, resolution_filter, site_filter,
				media_type_filter, source_id_filter, size_min, size_max, save_path, qb_category
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, name, store.AsString(payload["keyword"]), store.AsString(payload["category_filter"]), store.AsFloat(payload["min_rating"]),
			store.AsString(payload["resolution_filter"]), store.AsString(payload["site_filter"]), store.AsString(payload["media_type_filter"]),
			store.AsString(payload["source_id_filter"]), store.AsFloat(payload["size_min"]), store.AsFloat(payload["size_max"]),
			store.AsString(payload["save_path"]), store.AsString(payload["qb_category"]))
		if err != nil {
			s.writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		id, _ := res.LastInsertId()
		s.writeJSON(w, http.StatusOK, map[string]any{"id": id, "message": "rule created"})
	default:
		s.methodNotAllowed(w)
	}
}

func (s *Server) handleRuleByID(w http.ResponseWriter, r *http.Request) {
	ruleID, ok := pathInt(r.URL.Path, "/api/rules/")
	if !ok {
		s.writeJSON(w, http.StatusNotFound, map[string]any{"error": "not found"})
		return
	}
	switch r.Method {
	case http.MethodPut:
		var payload map[string]any
		if err := s.decodeJSON(r, &payload); err != nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid request body"})
			return
		}
		fields := []string{}
		args := []any{}
		for _, key := range []string{"name", "enabled", "keyword", "category_filter", "min_rating", "resolution_filter", "site_filter", "media_type_filter", "source_id_filter", "size_min", "size_max", "save_path", "qb_category"} {
			if _, exists := payload[key]; exists {
				fields = append(fields, key+" = ?")
				args = append(args, payload[key])
			}
		}
		if len(fields) > 0 {
			args = append(args, ruleID)
			if err := s.store.Exec(`UPDATE download_rules SET `+strings.Join(fields, ", ")+`, updated_at = datetime('now') WHERE id = ?`, args...); err != nil {
				s.writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
				return
			}
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"message": "rule updated"})
	case http.MethodDelete:
		if err := s.store.Exec(`DELETE FROM download_rules WHERE id = ?`, ruleID); err != nil {
			s.writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"message": "rule deleted"})
	default:
		s.methodNotAllowed(w)
	}
}

func (s *Server) handleRulesCheck(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.methodNotAllowed(w)
		return
	}
	count, err := s.core.CheckRules()
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"message": fmt.Sprintf("rules checked: %d downloaded", count), "count": count})
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		rows, err := s.store.QueryMaps(`SELECT key, value FROM settings`)
		if err != nil {
			s.writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		result := map[string]any{}
		for _, row := range rows {
			key := store.AsString(row["key"])
			if key == "auth_password_hash" {
				continue
			}
			result[key] = row["value"]
		}
		s.writeJSON(w, http.StatusOK, result)
	case http.MethodPost:
		var payload map[string]any
		if err := s.decodeJSON(r, &payload); err != nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid request body"})
			return
		}
		for key, value := range payload {
			if key == "auth_password" {
				if strings.TrimSpace(store.AsString(value)) != "" {
					_ = s.store.SetSetting("auth_password_hash", sha256Hex(store.AsString(value)))
				}
				continue
			}
			if key == "auth_password_hash" {
				continue
			}
			_ = s.store.SetSetting(key, store.AsString(value))
		}
		if _, exists := payload["rss_refresh_interval"]; exists {
			s.scheduler.RestartGlobal()
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"message": "settings saved"})
	default:
		s.methodNotAllowed(w)
	}
}

func (s *Server) handleRegeneratePasskey(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.methodNotAllowed(w)
		return
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("%d", time.Now().UnixNano())))
	newKey := fmt.Sprintf("%x", sum)[:24]
	_ = s.store.SetSetting("auth_passkey", newKey)
	s.writeJSON(w, http.StatusOK, map[string]any{"passkey": newKey, "message": "passkey regenerated"})
}

func (s *Server) handleTestTMDB(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.methodNotAllowed(w)
		return
	}
	var payload map[string]any
	_ = s.decodeJSON(r, &payload)
	ok, msg := s.integrations.TMDBTestAPIKey(store.AsString(payload["api_key"]))
	s.writeJSON(w, http.StatusOK, map[string]any{"success": ok, "message": msg})
}

func (s *Server) handleTestQB(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.methodNotAllowed(w)
		return
	}
	var payload map[string]any
	_ = s.decodeJSON(r, &payload)
	clientID := store.AsInt(payload["client_id"])
	if clientID > 0 {
		row, err := s.store.QueryMap(`SELECT * FROM qb_clients WHERE id = ?`, clientID)
		if err != nil {
			s.writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		if row == nil {
			s.writeJSON(w, http.StatusNotFound, map[string]any{"success": false, "message": "qb client not found"})
			return
		}
		ok, msg := s.integrations.QBTestConnection(store.AsString(row["url"]), store.AsString(row["username"]), store.AsString(row["password"]))
		s.writeJSON(w, http.StatusOK, map[string]any{"success": ok, "message": msg})
		return
	}

	ok, msg := s.integrations.QBTestConnection(store.AsString(payload["url"]), store.AsString(payload["username"]), store.AsString(payload["password"]))
	s.writeJSON(w, http.StatusOK, map[string]any{"success": ok, "message": msg})
}

func (s *Server) handleQBClients(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		rows, err := s.store.QueryMaps(`SELECT * FROM qb_clients ORDER BY is_default DESC, created_at ASC`)
		if err != nil {
			s.writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		for _, row := range rows {
			if store.AsString(row["password"]) != "" {
				row["password"] = "********"
			}
		}
		s.writeJSON(w, http.StatusOK, rows)
	case http.MethodPost:
		var payload map[string]any
		if err := s.decodeJSON(r, &payload); err != nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid request body"})
			return
		}
		name := strings.TrimSpace(store.AsString(payload["name"]))
		urlValue := strings.TrimSpace(store.AsString(payload["url"]))
		if name == "" || urlValue == "" {
			s.writeJSON(w, http.StatusBadRequest, map[string]any{"error": "name and url are required"})
			return
		}
		count := s.scalarInt(`SELECT COUNT(*) FROM qb_clients`)
		isDefault := 0
		if count == 0 || store.AsBool(payload["is_default"]) {
			isDefault = 1
			_ = s.store.Exec(`UPDATE qb_clients SET is_default = 0`)
		}

		res, err := s.store.ExecResult(`
			INSERT INTO qb_clients (name, url, username, password, is_default, size_min, size_max)
			VALUES (?, ?, ?, ?, ?, ?, ?)
		`, name, urlValue, firstNonEmpty(store.AsString(payload["username"]), "admin"), store.AsString(payload["password"]), isDefault, store.AsFloat(payload["size_min"]), store.AsFloat(payload["size_max"]))
		if err != nil {
			s.writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		id, _ := res.LastInsertId()
		s.writeJSON(w, http.StatusOK, map[string]any{"id": id, "message": "qb client created"})
	default:
		s.methodNotAllowed(w)
	}
}

func (s *Server) handleQBClientByID(w http.ResponseWriter, r *http.Request) {
	clientID, ok := pathInt(r.URL.Path, "/api/qb-clients/")
	if !ok {
		s.writeJSON(w, http.StatusNotFound, map[string]any{"error": "not found"})
		return
	}

	if strings.HasSuffix(r.URL.Path, "/default") {
		if r.Method != http.MethodPost {
			s.methodNotAllowed(w)
			return
		}
		_ = s.store.Exec(`UPDATE qb_clients SET is_default = 0`)
		_ = s.store.Exec(`UPDATE qb_clients SET is_default = 1 WHERE id = ?`, clientID)
		s.writeJSON(w, http.StatusOK, map[string]any{"message": "default qb client updated"})
		return
	}

	switch r.Method {
	case http.MethodPut:
		var payload map[string]any
		if err := s.decodeJSON(r, &payload); err != nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid request body"})
			return
		}
		fields := []string{}
		args := []any{}
		for _, key := range []string{"name", "url", "username", "password", "size_min", "size_max"} {
			if value, exists := payload[key]; exists {
				if key == "password" && store.AsString(value) == "********" {
					continue
				}
				fields = append(fields, key+" = ?")
				args = append(args, value)
			}
		}
		if len(fields) > 0 {
			args = append(args, clientID)
			if err := s.store.Exec(`UPDATE qb_clients SET `+strings.Join(fields, ", ")+`, updated_at = datetime('now') WHERE id = ?`, args...); err != nil {
				s.writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
				return
			}
		}
		if value, exists := payload["is_default"]; exists && store.AsBool(value) {
			_ = s.store.Exec(`UPDATE qb_clients SET is_default = 0`)
			_ = s.store.Exec(`UPDATE qb_clients SET is_default = 1, updated_at = datetime('now') WHERE id = ?`, clientID)
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"message": "qb client updated"})
	case http.MethodDelete:
		row, _ := s.store.QueryMap(`SELECT is_default FROM qb_clients WHERE id = ?`, clientID)
		_ = s.store.Exec(`DELETE FROM qb_clients WHERE id = ?`, clientID)
		if row != nil && store.AsBool(row["is_default"]) {
			first, _ := s.store.QueryMap(`SELECT id FROM qb_clients ORDER BY id LIMIT 1`)
			if first != nil {
				_ = s.store.Exec(`UPDATE qb_clients SET is_default = 1 WHERE id = ?`, store.AsInt(first["id"]))
			}
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"message": "qb client deleted"})
	default:
		s.methodNotAllowed(w)
	}
}

func (s *Server) handleTMDBSearch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.methodNotAllowed(w)
		return
	}
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if query == "" {
		s.writeJSON(w, http.StatusOK, []any{})
		return
	}
	results, err := s.integrations.TMDBSearchForSubscribe(query)
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	s.writeJSON(w, http.StatusOK, results)
}

func (s *Server) handleTMDBTVDetails(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet || !strings.HasSuffix(r.URL.Path, "/details") {
		s.methodNotAllowed(w)
		return
	}
	raw := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/tmdb/tv/"), "/details")
	tmdbID, err := strconv.Atoi(strings.Trim(raw, "/"))
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid tmdb id"})
		return
	}
	details, err := s.integrations.TMDBGetTVDetails(tmdbID)
	if err != nil || details == nil {
		s.writeJSON(w, http.StatusNotFound, map[string]any{"error": "not found"})
		return
	}
	s.writeJSON(w, http.StatusOK, details)
}

func (s *Server) handleSubscriptions(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		rows, err := s.store.QueryMaps(`SELECT * FROM subscriptions ORDER BY created_at DESC`)
		if err != nil {
			s.writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		s.writeJSON(w, http.StatusOK, rows)
	case http.MethodPost:
		var payload map[string]any
		if err := s.decodeJSON(r, &payload); err != nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid request body"})
			return
		}
		result := service.TMDBResult{
			TMDBID:        store.AsInt(payload["tmdb_id"]),
			TMDBType:      firstNonEmpty(store.AsString(payload["tmdb_type"]), "tv"),
			Title:         store.AsString(payload["title"]),
			OriginalTitle: store.AsString(payload["original_title"]),
			PosterURL:     store.AsString(payload["poster_url"]),
			BackdropURL:   store.AsString(payload["backdrop_url"]),
			Rating:        store.AsFloat(payload["rating"]),
			Overview:      store.AsString(payload["overview"]),
			Year:          store.AsString(payload["year"]),
		}
		if result.TMDBID == 0 || strings.TrimSpace(result.Title) == "" {
			s.writeJSON(w, http.StatusBadRequest, map[string]any{"error": "tmdb_id and title are required"})
			return
		}
		id, err := s.core.AddSubscriptionFromTMDB(result, payload)
		if err != nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		if store.AsBool(payload["search_existing"]) {
			_, _ = s.core.CheckSubscriptions()
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"id": id, "message": "subscription created"})
	default:
		s.methodNotAllowed(w)
	}
}

func (s *Server) handleSubscriptionByID(w http.ResponseWriter, r *http.Request) {
	subID, ok := pathInt(r.URL.Path, "/api/subscriptions/")
	if !ok {
		s.writeJSON(w, http.StatusNotFound, map[string]any{"error": "not found"})
		return
	}

	switch r.Method {
	case http.MethodGet:
		row, err := s.store.QueryMap(`SELECT * FROM subscriptions WHERE id = ?`, subID)
		if err != nil {
			s.writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		if row == nil {
			s.writeJSON(w, http.StatusNotFound, map[string]any{"error": "subscription not found"})
			return
		}
		s.writeJSON(w, http.StatusOK, row)
	case http.MethodPut:
		var payload map[string]any
		if err := s.decodeJSON(r, &payload); err != nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid request body"})
			return
		}
		fields := []string{}
		args := []any{}
		for _, key := range []string{"enabled", "resolution_filter", "codec_filter", "source_filter", "group_filter", "site_filter", "season_filter", "save_path", "qb_category", "qb_client_id"} {
			if _, exists := payload[key]; exists {
				fields = append(fields, key+" = ?")
				args = append(args, payload[key])
			}
		}
		if len(fields) > 0 {
			args = append(args, subID)
			if err := s.store.Exec(`UPDATE subscriptions SET `+strings.Join(fields, ", ")+`, updated_at = datetime('now') WHERE id = ?`, args...); err != nil {
				s.writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
				return
			}
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"message": "subscription updated"})
	case http.MethodDelete:
		if err := s.store.Exec(`DELETE FROM subscriptions WHERE id = ?`, subID); err != nil {
			s.writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"message": "subscription deleted"})
	default:
		s.methodNotAllowed(w)
	}
}

func (s *Server) handleSubscriptionsCheck(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.methodNotAllowed(w)
		return
	}
	count, err := s.core.CheckSubscriptions()
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"message": fmt.Sprintf("subscriptions checked: %d downloaded", count), "count": count})
}

func (s *Server) handleIdentifyRules(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		rows, err := s.store.QueryMaps(`SELECT * FROM identify_rules ORDER BY created_at DESC`)
		if err != nil {
			s.writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		s.writeJSON(w, http.StatusOK, rows)
	case http.MethodPost:
		var payload map[string]any
		if err := s.decodeJSON(r, &payload); err != nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid request body"})
			return
		}
		pattern := strings.TrimSpace(store.AsString(payload["pattern"]))
		replacement := strings.TrimSpace(store.AsString(payload["replacement"]))
		if pattern == "" {
			s.writeJSON(w, http.StatusBadRequest, map[string]any{"error": "pattern is required"})
			return
		}
		res, err := s.store.ExecResult(`INSERT INTO identify_rules (pattern, replacement) VALUES (?, ?)`, pattern, replacement)
		if err != nil {
			s.writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		id, _ := res.LastInsertId()
		s.writeJSON(w, http.StatusOK, map[string]any{"id": id, "message": "identify rule created"})
	default:
		s.methodNotAllowed(w)
	}
}

func (s *Server) handleIdentifyRuleByID(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		s.methodNotAllowed(w)
		return
	}
	ruleID, ok := pathInt(r.URL.Path, "/api/identify-rules/")
	if !ok {
		s.writeJSON(w, http.StatusNotFound, map[string]any{"error": "not found"})
		return
	}
	if err := s.store.Exec(`DELETE FROM identify_rules WHERE id = ?`, ruleID); err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"message": "identify rule deleted"})
}

func (s *Server) handleConfigExport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.methodNotAllowed(w)
		return
	}
	content, err := s.integrations.ExportConfigJSON()
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename=pt-rss-config.json`)
	_, _ = w.Write(content)
}

func (s *Server) handleConfigImport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.methodNotAllowed(w)
		return
	}

	var payload map[string]any
	var err error
	if strings.Contains(r.Header.Get("Content-Type"), "multipart/form-data") {
		if err = r.ParseMultipartForm(8 << 20); err != nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid multipart form"})
			return
		}
		file, header, fileErr := r.FormFile("file")
		if fileErr != nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]any{"error": "missing uploaded file"})
			return
		}
		_ = file.Close()
		payload, err = readMultipartJSON(header)
	} else {
		err = s.decodeJSON(r, &payload)
	}
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json"})
		return
	}
	if payload == nil || payload["_meta"] == nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid config file"})
		return
	}

	results, err := s.integrations.ImportConfig(payload, r.URL.Query().Get("merge") == "1")
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	s.scheduler.RestartGlobal()
	s.scheduler.ReloadSourceJobs()
	s.writeJSON(w, http.StatusOK, map[string]any{"message": "config imported", "results": results})
}

func (s *Server) handleWebDAVTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.methodNotAllowed(w)
		return
	}
	ok, msg := s.integrations.TestWebDAV()
	s.writeJSON(w, http.StatusOK, map[string]any{"success": ok, "message": msg})
}

func (s *Server) handleWebDAVBackup(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.methodNotAllowed(w)
		return
	}
	ok, msg := s.integrations.DoWebDAVBackup()
	s.writeJSON(w, http.StatusOK, map[string]any{"success": ok, "message": msg})
}

func (s *Server) handleWebDAVImport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.methodNotAllowed(w)
		return
	}
	data, msg := s.integrations.WebDAVDownload()
	if data == nil {
		s.writeJSON(w, http.StatusOK, map[string]any{"success": false, "message": msg})
		return
	}
	results, err := s.integrations.ImportConfig(data, false)
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "message": err.Error()})
		return
	}
	s.scheduler.RestartGlobal()
	s.writeJSON(w, http.StatusOK, map[string]any{"success": true, "message": "webdav config imported", "results": results})
}

func (s *Server) scalarInt(query string) int {
	return s.scalarIntArgs(query)
}

func (s *Server) scalarIntArgs(query string, args ...any) int {
	var count int
	if err := s.store.DB.QueryRow(query, args...).Scan(&count); err != nil {
		return 0
	}
	return count
}

func anyIDs(value any) []int {
	raw, _ := value.([]any)
	ids := make([]int, 0, len(raw))
	for _, item := range raw {
		if id := store.AsInt(item); id > 0 {
			ids = append(ids, id)
		}
	}
	return ids
}

func buildInDelete(base string, ids []int) (string, []any) {
	parts := strings.Split(base, "(?)")
	placeholders := strings.TrimRight(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, 0, len(ids))
	for _, id := range ids {
		args = append(args, id)
	}
	return parts[0] + "(" + placeholders + ")" + parts[1], args
}

func intQuery(r *http.Request, key string, fallback int) int {
	value, err := strconv.Atoi(r.URL.Query().Get(key))
	if err != nil || value <= 0 {
		return fallback
	}
	return value
}

func pages(total, perPage int) int {
	if perPage <= 0 {
		return 1
	}
	if total == 0 {
		return 0
	}
	return (total + perPage - 1) / perPage
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func fallbackRows(rows []map[string]any) []map[string]any {
	if rows == nil {
		return []map[string]any{}
	}
	return rows
}
