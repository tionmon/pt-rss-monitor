package service

import (
	"bytes"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"pt-rss-monitor/internal/store"
)

const (
	tmdbBaseURL      = "https://api.themoviedb.org/3"
	tmdbImageBase    = "https://image.tmdb.org/t/p/w500"
	tmdbBackdropBase = "https://image.tmdb.org/t/p/w1280"
)

type TMDBResult struct {
	TMDBID        int     `json:"tmdb_id"`
	TMDBType      string  `json:"tmdb_type"`
	Title         string  `json:"title"`
	OriginalTitle string  `json:"original_title"`
	PosterURL     string  `json:"poster_url"`
	BackdropURL   string  `json:"backdrop_url"`
	Rating        float64 `json:"rating"`
	Overview      string  `json:"overview"`
	ReleaseDate   string  `json:"release_date"`
	Year          string  `json:"year"`
}

type IntegrationService struct {
	store *store.Store
	http  *http.Client

	embyMu       sync.Mutex
	embyEpisodes map[string]map[int]struct{}

	tgMu         sync.Mutex
	tgPendingSub map[string][]TMDBResult
}

func NewIntegrationService(st *store.Store) *IntegrationService {
	return &IntegrationService{
		store: st,
		http: &http.Client{
			Timeout: 20 * time.Second,
		},
		embyEpisodes: make(map[string]map[int]struct{}),
		tgPendingSub: make(map[string][]TMDBResult),
	}
}

func (s *IntegrationService) TMDBSearchForSubscribe(query string) ([]TMDBResult, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return []TMDBResult{}, nil
	}

	if regexp.MustCompile(`^\d+$`).MatchString(query) {
		id, _ := strconv.Atoi(query)
		results := []TMDBResult{}
		if item, _ := s.TMDBGetDetail(id, "movie"); item != nil {
			results = append(results, *item)
		}
		if item, _ := s.TMDBGetDetail(id, "tv"); item != nil {
			results = append(results, *item)
		}
		return results, nil
	}

	data, err := s.tmdbRequest("/search/multi", map[string]string{"query": query})
	if err != nil {
		return nil, err
	}
	items, _ := data["results"].([]any)
	results := make([]TMDBResult, 0, len(items))
	for _, item := range items {
		row, _ := item.(map[string]any)
		switch store.AsString(row["media_type"]) {
		case "movie":
			result := formatMovie(row)
			result.Year = yearFromDate(store.AsString(row["release_date"]))
			results = append(results, result)
		case "tv":
			result := formatTV(row)
			result.Year = yearFromDate(store.AsString(row["first_air_date"]))
			results = append(results, result)
		}
		if len(results) >= 12 {
			break
		}
	}
	return results, nil
}

func (s *IntegrationService) TMDBIdentify(name string, year int, mediaType string) (*TMDBResult, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, nil
	}

	if item, err := s.tmdbSearchTyped(name, year, mediaType); err != nil || item != nil {
		return item, err
	}

	cleaned := regexp.MustCompile(`(?i)\s+S\d+E?\d*$`).ReplaceAllString(name, "")
	cleaned = regexp.MustCompile(`\s+(?:19|20)\d{2}$`).ReplaceAllString(cleaned, "")
	cleaned = regexp.MustCompile(`\s+\d+$`).ReplaceAllString(cleaned, "")
	cleaned = strings.TrimSpace(cleaned)
	if cleaned != "" && cleaned != name {
		if item, err := s.tmdbSearchTyped(cleaned, 0, mediaType); err != nil || item != nil {
			return item, err
		}
	}

	if item, err := s.tmdbSearchMulti(name); err != nil || item != nil {
		return item, err
	}
	if cleaned != "" && cleaned != name {
		return s.tmdbSearchMulti(cleaned)
	}
	return nil, nil
}

func (s *IntegrationService) TMDBGetDetail(tmdbID int, tmdbType string) (*TMDBResult, error) {
	data, err := s.tmdbRequest(fmt.Sprintf("/%s/%d", tmdbType, tmdbID), nil)
	if err != nil || data == nil {
		return nil, err
	}
	var result TMDBResult
	if tmdbType == "tv" {
		result = formatTV(data)
		result.Year = yearFromDate(store.AsString(data["first_air_date"]))
	} else {
		result = formatMovie(data)
		result.Year = yearFromDate(store.AsString(data["release_date"]))
	}
	return &result, nil
}

func (s *IntegrationService) TMDBGetTVDetails(tmdbID int) (map[string]any, error) {
	data, err := s.tmdbRequest(fmt.Sprintf("/tv/%d", tmdbID), nil)
	if err != nil {
		return nil, err
	}
	seasonsRaw, _ := data["seasons"].([]any)
	seasons := make([]map[string]any, 0, len(seasonsRaw))
	for _, item := range seasonsRaw {
		row, _ := item.(map[string]any)
		if store.AsInt(row["season_number"]) <= 0 {
			continue
		}
		seasons = append(seasons, map[string]any{
			"season_number": store.AsInt(row["season_number"]),
			"name":          store.AsString(row["name"]),
			"episode_count": store.AsInt(row["episode_count"]),
			"air_date":      store.AsString(row["air_date"]),
		})
	}
	return map[string]any{
		"tmdb_id":           store.AsInt(data["id"]),
		"title":             store.AsString(data["name"]),
		"original_title":    store.AsString(data["original_name"]),
		"seasons":           seasons,
		"number_of_seasons": store.AsInt(data["number_of_seasons"]),
		"status":            store.AsString(data["status"]),
	}, nil
}

func (s *IntegrationService) TMDBTestAPIKey(apiKey string) (bool, string) {
	if apiKey == "" {
		apiKey = s.store.GetSetting("tmdb_api_key", "")
	}
	if apiKey == "" {
		return false, "api key is empty"
	}

	req, _ := http.NewRequest(http.MethodGet, tmdbBaseURL+"/configuration", nil)
	q := req.URL.Query()
	q.Set("api_key", apiKey)
	req.URL.RawQuery = q.Encode()
	resp, err := s.http.Do(req)
	if err != nil {
		return false, "connection failed: " + err.Error()
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
		return true, "tmdb api key is valid"
	case http.StatusUnauthorized:
		return false, "invalid api key"
	default:
		return false, fmt.Sprintf("request failed: http %d", resp.StatusCode)
	}
}

func (s *IntegrationService) QBTestConnection(urlValue, username, password string) (bool, string) {
	client := &QBClient{
		URL:      strings.TrimRight(urlValue, "/"),
		Username: username,
		Password: password,
		HTTP:     s.http,
	}
	return client.Test()
}

func (s *IntegrationService) QBClientByID(clientID int) (*QBClient, error) {
	var (
		row map[string]any
		err error
	)
	if clientID > 0 {
		row, err = s.store.QueryMap(`SELECT * FROM qb_clients WHERE id = ?`, clientID)
	} else {
		row, err = s.store.QueryMap(`SELECT * FROM qb_clients WHERE is_default = 1 LIMIT 1`)
		if err == nil && row == nil {
			row, err = s.store.QueryMap(`SELECT * FROM qb_clients ORDER BY id LIMIT 1`)
		}
	}
	if err != nil {
		return nil, err
	}
	if row == nil {
		return &QBClient{
			URL:      "http://127.0.0.1:8080",
			Username: "admin",
			Password: "",
			HTTP:     s.http,
		}, nil
	}
	return &QBClient{
		URL:      strings.TrimRight(store.AsString(row["url"]), "/"),
		Username: store.AsString(row["username"]),
		Password: store.AsString(row["password"]),
		HTTP:     s.http,
	}, nil
}

func (s *IntegrationService) QBClientForTorrent(clientID int, torrent map[string]any) (*QBClient, error) {
	if clientID > 0 {
		return s.QBClientByID(clientID)
	}

	rows, err := s.store.QueryMaps(`SELECT * FROM qb_clients ORDER BY is_default DESC, created_at ASC, id ASC`)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return s.QBClientByID(0)
	}

	sizeGB := float64(store.AsInt(torrent["size"])) / (1024 * 1024 * 1024)
	if sizeGB > 0 {
		for _, row := range rows {
			minSize := store.AsFloat(row["size_min"])
			maxSize := store.AsFloat(row["size_max"])
			if minSize > 0 && sizeGB < minSize {
				continue
			}
			if maxSize > 0 && sizeGB > maxSize {
				continue
			}
			return &QBClient{
				URL:      strings.TrimRight(store.AsString(row["url"]), "/"),
				Username: store.AsString(row["username"]),
				Password: store.AsString(row["password"]),
				HTTP:     s.http,
			}, nil
		}
		return nil, fmt.Errorf("no downloader matched torrent size %.2f GB", sizeGB)
	}

	return &QBClient{
		URL:      strings.TrimRight(store.AsString(rows[0]["url"]), "/"),
		Username: store.AsString(rows[0]["username"]),
		Password: store.AsString(rows[0]["password"]),
		HTTP:     s.http,
	}, nil
}

func (s *IntegrationService) ExportConfig() (map[string]any, error) {
	tables := []string{"settings", "rss_sources", "download_rules", "subscriptions", "qb_clients", "identify_rules"}
	out := map[string]any{
		"_meta": map[string]any{
			"version":     1,
			"exported_at": time.Now().Format(time.RFC3339),
			"app":         "pt-rss-monitor-go",
		},
	}
	for _, table := range tables {
		rows, err := s.store.QueryMaps(`SELECT * FROM ` + table)
		if err != nil {
			return nil, err
		}
		out[table] = rows
	}
	return out, nil
}

func (s *IntegrationService) ExportConfigJSON() ([]byte, error) {
	data, err := s.ExportConfig()
	if err != nil {
		return nil, err
	}
	return json.MarshalIndent(data, "", "  ")
}

func (s *IntegrationService) ImportConfig(payload map[string]any, merge bool) (map[string]any, error) {
	tables := []string{"settings", "rss_sources", "download_rules", "subscriptions", "qb_clients", "identify_rules"}
	results := map[string]any{}

	tx, err := s.store.DB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	for _, table := range tables {
		value, ok := payload[table]
		if !ok {
			continue
		}
		rows, _ := value.([]any)
		if !merge {
			if _, err := tx.Exec(`DELETE FROM ` + table); err != nil {
				return nil, err
			}
		}
		if table == "settings" {
			count := 0
			for _, item := range rows {
				row, _ := item.(map[string]any)
				if _, err := tx.Exec(`INSERT OR REPLACE INTO settings (key, value) VALUES (?, ?)`, store.AsString(row["key"]), store.AsString(row["value"])); err != nil {
					return nil, err
				}
				count++
			}
			results[table] = count
			continue
		}

		count := 0
		for _, item := range rows {
			row, _ := item.(map[string]any)
			cols := make([]string, 0, len(row))
			for key := range row {
				if key == "id" {
					continue
				}
				cols = append(cols, key)
			}
			sort.Strings(cols)
			args := make([]any, 0, len(cols))
			for _, col := range cols {
				args = append(args, row[col])
			}
			placeholders := strings.TrimRight(strings.Repeat("?,", len(cols)), ",")
			stmt := fmt.Sprintf(`INSERT OR REPLACE INTO %s (%s) VALUES (%s)`, table, strings.Join(cols, ","), placeholders)
			if _, err := tx.Exec(stmt, args...); err != nil {
				return nil, err
			}
			count++
		}
		results[table] = count
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return results, nil
}

func (s *IntegrationService) ConfigHash() (string, error) {
	data, err := s.ExportConfig()
	if err != nil {
		return "", err
	}
	delete(data, "_meta")
	raw, err := json.Marshal(data)
	if err != nil {
		return "", err
	}
	sum := md5.Sum(raw)
	return hex.EncodeToString(sum[:]), nil
}

func (s *IntegrationService) TestWebDAV() (bool, string) {
	base := strings.TrimRight(s.store.GetSetting("webdav_url", ""), "/")
	path := strings.TrimRight(s.store.GetSetting("webdav_path", "/"), "/")
	username := s.store.GetSetting("webdav_username", "")
	password := s.store.GetSetting("webdav_password", "")
	if base == "" {
		return false, "webdav url is not configured"
	}

	req, _ := http.NewRequest("PROPFIND", base+path+"/", nil)
	req.SetBasicAuth(username, password)
	req.Header.Set("Depth", "0")
	resp, err := s.http.Do(req)
	if err != nil {
		return false, "cannot connect to webdav server"
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK, http.StatusMultiStatus:
		return true, "connection successful"
	case http.StatusUnauthorized:
		return false, "authentication failed"
	case http.StatusNotFound:
		return false, "path not found"
	default:
		return false, fmt.Sprintf("http %d", resp.StatusCode)
	}
}

func (s *IntegrationService) DoWebDAVBackup() (bool, string) {
	if s.store.GetSetting("webdav_enabled", "0") != "1" {
		return false, "webdav backup is disabled"
	}
	currentHash, err := s.ConfigHash()
	if err != nil {
		return false, err.Error()
	}
	if currentHash == s.store.GetSetting("_webdav_last_hash", "") {
		return true, "no config changes"
	}
	content, err := s.ExportConfigJSON()
	if err != nil {
		return false, err.Error()
	}
	ok, msg := s.webdavUpload(content, "pt-rss-config.json")
	if ok {
		_ = s.store.SetSetting("_webdav_last_hash", currentHash)
		_ = s.store.SetSetting("_webdav_last_backup", time.Now().Format(time.RFC3339))
	}
	return ok, msg
}

func (s *IntegrationService) WebDAVDownload() (map[string]any, string) {
	base := strings.TrimRight(s.store.GetSetting("webdav_url", ""), "/")
	path := strings.TrimRight(s.store.GetSetting("webdav_path", "/"), "/")
	username := s.store.GetSetting("webdav_username", "")
	password := s.store.GetSetting("webdav_password", "")
	if base == "" || username == "" {
		return nil, "webdav is not configured"
	}

	req, _ := http.NewRequest(http.MethodGet, base+path+"/pt-rss-config.json", nil)
	req.SetBasicAuth(username, password)
	resp, err := s.http.Do(req)
	if err != nil {
		return nil, err.Error()
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, "remote backup file not found"
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Sprintf("http %d", resp.StatusCode)
	}

	var data map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return nil, err.Error()
	}
	return data, "download successful"
}

func (s *IntegrationService) ClearEmbyCache() {
	s.embyMu.Lock()
	defer s.embyMu.Unlock()
	s.embyEpisodes = make(map[string]map[int]struct{})
}

func (s *IntegrationService) CheckEpisodeExists(name string, year int, seasonStr, episodeStr string) bool {
	host := strings.TrimRight(s.store.GetSetting("emby_host", ""), "/")
	apiKey := s.store.GetSetting("emby_api_key", "")
	enabled := s.store.GetSetting("emby_dedup_enabled", "0") == "1"
	if !enabled || host == "" || apiKey == "" {
		return false
	}

	seasonNum := parseSeasonNumber(seasonStr)
	episodes := parseEpisodeNumbers(episodeStr)
	if seasonNum == 0 || len(episodes) == 0 {
		return false
	}

	cacheKey := fmt.Sprintf("%s|%d|%d", strings.ToLower(strings.TrimSpace(name)), year, seasonNum)
	s.embyMu.Lock()
	existing, ok := s.embyEpisodes[cacheKey]
	s.embyMu.Unlock()
	if !ok {
		seriesID := s.searchSeries(host, apiKey, name, year)
		if seriesID == "" {
			s.embyMu.Lock()
			s.embyEpisodes[cacheKey] = map[int]struct{}{}
			s.embyMu.Unlock()
			return false
		}
		existing = s.loadSeasonEpisodes(host, apiKey, seriesID, seasonNum)
		s.embyMu.Lock()
		s.embyEpisodes[cacheKey] = existing
		s.embyMu.Unlock()
	}

	for _, ep := range episodes {
		if _, ok := existing[ep]; !ok {
			return false
		}
	}
	return true
}

func (s *IntegrationService) CheckMovieExists(name string, year int) bool {
	host := strings.TrimRight(s.store.GetSetting("emby_host", ""), "/")
	apiKey := s.store.GetSetting("emby_api_key", "")
	enabled := s.store.GetSetting("emby_dedup_enabled", "0") == "1"
	if !enabled || host == "" || apiKey == "" {
		return false
	}

	req, _ := http.NewRequest(http.MethodGet, host+"/emby/Items", nil)
	q := req.URL.Query()
	q.Set("api_key", apiKey)
	q.Set("SearchTerm", name)
	q.Set("IncludeItemTypes", "Movie")
	q.Set("Recursive", "true")
	q.Set("Fields", "ProductionYear,OriginalTitle")
	q.Set("Limit", "20")
	req.URL.RawQuery = q.Encode()
	resp, err := s.http.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()

	var data map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return false
	}
	items, _ := data["Items"].([]any)
	nameLower := strings.ToLower(strings.TrimSpace(name))
	for _, item := range items {
		row, _ := item.(map[string]any)
		itemName := strings.ToLower(strings.TrimSpace(store.AsString(row["Name"])))
		itemOriginal := strings.ToLower(strings.TrimSpace(store.AsString(row["OriginalTitle"])))
		if itemName != nameLower && itemOriginal != nameLower {
			continue
		}
		if year == 0 || store.AsInt(row["ProductionYear"]) == year {
			return true
		}
	}
	return false
}

func (s *IntegrationService) Notify(eventKey, message string) {
	if s.store.GetSetting("tg_enabled", "0") != "1" {
		return
	}
	token := s.store.GetSetting("tg_bot_token", "")
	chatID := s.store.GetSetting("tg_chat_id", "")
	if token == "" || chatID == "" {
		return
	}
	if s.store.GetSetting("tg_notify_"+eventKey, "1") != "1" {
		return
	}
	s.sendTelegramMessage(token, chatID, message)
}

func (s *IntegrationService) StartTelegramLoop(stop <-chan struct{}, onCheckSubs func() int, onAddSubscription func(TMDBResult) error) {
	go func() {
		offset := 0
		for {
			select {
			case <-stop:
				return
			default:
			}

			token := s.store.GetSetting("tg_bot_token", "")
			chatID := s.store.GetSetting("tg_chat_id", "")
			if s.store.GetSetting("tg_enabled", "0") != "1" || token == "" || chatID == "" {
				time.Sleep(10 * time.Second)
				continue
			}

			req, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("https://api.telegram.org/bot%s/getUpdates", token), nil)
			q := req.URL.Query()
			q.Set("offset", strconv.Itoa(offset))
			q.Set("timeout", "30")
			q.Set("allowed_updates", `["message"]`)
			req.URL.RawQuery = q.Encode()

			resp, err := s.http.Do(req)
			if err != nil {
				time.Sleep(5 * time.Second)
				continue
			}

			var data map[string]any
			if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
				resp.Body.Close()
				time.Sleep(5 * time.Second)
				continue
			}
			resp.Body.Close()

			results, _ := data["result"].([]any)
			for _, item := range results {
				update, _ := item.(map[string]any)
				offset = store.AsInt(update["update_id"]) + 1
				message, _ := update["message"].(map[string]any)
				if message == nil {
					continue
				}
				text := strings.TrimSpace(store.AsString(message["text"]))
				chat, _ := message["chat"].(map[string]any)
				currentChatID := store.AsString(chat["id"])
				if currentChatID != chatID || text == "" {
					continue
				}

				switch {
				case text == "匹配" || strings.EqualFold(text, "match"):
					s.sendTelegramMessage(token, chatID, "checking subscriptions...")
					count := onCheckSubs()
					s.sendTelegramMessage(token, chatID, fmt.Sprintf("subscription check completed: %d torrents downloaded", count))
				case strings.HasPrefix(text, "订阅 ") || strings.HasPrefix(strings.ToLower(text), "sub "):
					query := strings.TrimSpace(strings.TrimPrefix(text, "订阅 "))
					query = strings.TrimSpace(strings.TrimPrefix(query, "sub "))
					results, err := s.TMDBSearchForSubscribe(query)
					if err != nil || len(results) == 0 {
						s.sendTelegramMessage(token, chatID, "no matching result found")
						continue
					}
					s.tgMu.Lock()
					s.tgPendingSub[chatID] = results
					s.tgMu.Unlock()
					lines := []string{"search results (reply with the number to subscribe)"}
					for i, result := range results {
						typeLabel := "movie"
						if result.TMDBType == "tv" {
							typeLabel = "tv"
						}
						lines = append(lines, fmt.Sprintf("%d. %s (%s) [%s]", i+1, result.Title, result.Year, typeLabel))
					}
					s.sendTelegramMessage(token, chatID, strings.Join(lines, "\n"))
				case regexp.MustCompile(`^\d+$`).MatchString(text):
					idx, _ := strconv.Atoi(text)
					s.tgMu.Lock()
					pending := s.tgPendingSub[chatID]
					if idx >= 1 && idx <= len(pending) {
						selected := pending[idx-1]
						delete(s.tgPendingSub, chatID)
						s.tgMu.Unlock()
						if err := onAddSubscription(selected); err != nil {
							s.sendTelegramMessage(token, chatID, "subscription failed: "+err.Error())
						} else {
							count := onCheckSubs()
							msg := "subscription added: " + selected.Title
							if count > 0 {
								msg += fmt.Sprintf("\nmatched %d torrents and started downloads", count)
							}
							s.sendTelegramMessage(token, chatID, msg)
						}
					} else {
						s.tgMu.Unlock()
					}
				}
			}
		}
	}()
}

type QBClient struct {
	URL      string
	Username string
	Password string
	HTTP     *http.Client
}

func (c *QBClient) Test() (bool, string) {
	if err := c.login(); err != nil {
		return false, err.Error()
	}

	req, _ := http.NewRequest(http.MethodGet, c.URL+"/api/v2/app/version", nil)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return false, err.Error()
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return true, fmt.Sprintf("connection successful, qBittorrent version: %s", strings.TrimSpace(string(body)))
}

func (c *QBClient) AddTorrentURL(torrentURL, savePath, category string) (bool, string) {
	if err := c.login(); err != nil {
		return false, err.Error()
	}

	form := url.Values{}
	form.Set("urls", torrentURL)
	if savePath != "" {
		form.Set("savepath", savePath)
	}
	if category != "" {
		form.Set("category", category)
	}

	resp, err := c.HTTP.Post(c.URL+"/api/v2/torrents/add", "application/x-www-form-urlencoded", strings.NewReader(form.Encode()))
	if err != nil {
		return false, err.Error()
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode == http.StatusOK && strings.TrimSpace(string(body)) == "Ok." {
		return true, "torrent added successfully"
	}
	return false, "add torrent failed: " + strings.TrimSpace(string(body))
}

func (c *QBClient) login() error {
	form := url.Values{}
	form.Set("username", c.Username)
	form.Set("password", c.Password)
	resp, err := c.HTTP.Post(c.URL+"/api/v2/auth/login", "application/x-www-form-urlencoded", strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if strings.TrimSpace(string(body)) != "Ok." {
		return errors.New("qBittorrent login failed")
	}
	return nil
}

func (s *IntegrationService) tmdbRequest(path string, params map[string]string) (map[string]any, error) {
	apiKey := s.store.GetSetting("tmdb_api_key", "")
	if apiKey == "" {
		return nil, errors.New("tmdb api key is not configured")
	}

	req, _ := http.NewRequest(http.MethodGet, tmdbBaseURL+path, nil)
	q := req.URL.Query()
	q.Set("api_key", apiKey)
	q.Set("language", s.store.GetSetting("tmdb_language", "zh-CN"))
	for key, value := range params {
		if value != "" {
			q.Set(key, value)
		}
	}
	req.URL.RawQuery = q.Encode()

	resp, err := s.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("tmdb http %d", resp.StatusCode)
	}
	var data map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return nil, err
	}
	return data, nil
}

func (s *IntegrationService) tmdbSearchTyped(name string, year int, mediaType string) (*TMDBResult, error) {
	if mediaType == "tv" {
		if item, err := s.tmdbSearchTV(name, year); err != nil || item != nil {
			return item, err
		}
		return s.tmdbSearchMovie(name, year)
	}
	if item, err := s.tmdbSearchMovie(name, year); err != nil || item != nil {
		return item, err
	}
	return s.tmdbSearchTV(name, year)
}

func (s *IntegrationService) tmdbSearchMovie(name string, year int) (*TMDBResult, error) {
	params := map[string]string{"query": name}
	if year > 0 {
		params["year"] = strconv.Itoa(year)
	}
	data, err := s.tmdbRequest("/search/movie", params)
	if err != nil {
		return nil, err
	}
	results, _ := data["results"].([]any)
	if len(results) == 0 && year > 0 {
		delete(params, "year")
		data, err = s.tmdbRequest("/search/movie", params)
		if err != nil {
			return nil, err
		}
		results, _ = data["results"].([]any)
	}
	if len(results) == 0 {
		return nil, nil
	}
	row, _ := results[0].(map[string]any)
	result := formatMovie(row)
	return &result, nil
}

func (s *IntegrationService) tmdbSearchTV(name string, year int) (*TMDBResult, error) {
	params := map[string]string{"query": name}
	if year > 0 {
		params["first_air_date_year"] = strconv.Itoa(year)
	}
	data, err := s.tmdbRequest("/search/tv", params)
	if err != nil {
		return nil, err
	}
	results, _ := data["results"].([]any)
	if len(results) == 0 && year > 0 {
		delete(params, "first_air_date_year")
		data, err = s.tmdbRequest("/search/tv", params)
		if err != nil {
			return nil, err
		}
		results, _ = data["results"].([]any)
	}
	if len(results) == 0 {
		return nil, nil
	}
	row, _ := results[0].(map[string]any)
	result := formatTV(row)
	return &result, nil
}

func (s *IntegrationService) tmdbSearchMulti(name string) (*TMDBResult, error) {
	data, err := s.tmdbRequest("/search/multi", map[string]string{"query": name})
	if err != nil {
		return nil, err
	}
	results, _ := data["results"].([]any)
	for _, item := range results {
		row, _ := item.(map[string]any)
		switch store.AsString(row["media_type"]) {
		case "movie":
			result := formatMovie(row)
			return &result, nil
		case "tv":
			result := formatTV(row)
			return &result, nil
		}
	}
	return nil, nil
}

func formatMovie(row map[string]any) TMDBResult {
	return TMDBResult{
		TMDBID:        store.AsInt(row["id"]),
		TMDBType:      "movie",
		Title:         store.AsString(row["title"]),
		OriginalTitle: store.AsString(row["original_title"]),
		PosterURL:     imageURL(tmdbImageBase, store.AsString(row["poster_path"])),
		BackdropURL:   imageURL(tmdbBackdropBase, store.AsString(row["backdrop_path"])),
		Rating:        store.AsFloat(row["vote_average"]),
		Overview:      store.AsString(row["overview"]),
		ReleaseDate:   store.AsString(row["release_date"]),
	}
}

func formatTV(row map[string]any) TMDBResult {
	return TMDBResult{
		TMDBID:        store.AsInt(row["id"]),
		TMDBType:      "tv",
		Title:         store.AsString(row["name"]),
		OriginalTitle: store.AsString(row["original_name"]),
		PosterURL:     imageURL(tmdbImageBase, store.AsString(row["poster_path"])),
		BackdropURL:   imageURL(tmdbBackdropBase, store.AsString(row["backdrop_path"])),
		Rating:        store.AsFloat(row["vote_average"]),
		Overview:      store.AsString(row["overview"]),
		ReleaseDate:   store.AsString(row["first_air_date"]),
	}
}

func imageURL(base, path string) string {
	if path == "" {
		return ""
	}
	return base + path
}

func yearFromDate(value string) string {
	if len(value) >= 4 {
		return value[:4]
	}
	return ""
}

func parseSeasonNumber(value string) int {
	m := regexp.MustCompile(`(?i)^S(\d+)$`).FindStringSubmatch(strings.TrimSpace(value))
	if len(m) != 2 {
		return 0
	}
	num, _ := strconv.Atoi(m[1])
	return num
}

func parseEpisodeNumbers(value string) []int {
	value = strings.ToUpper(strings.TrimSpace(value))
	if value == "" {
		return nil
	}
	if m := regexp.MustCompile(`^E(\d+)-?E(\d+)$`).FindStringSubmatch(value); len(m) == 3 {
		start, _ := strconv.Atoi(m[1])
		end, _ := strconv.Atoi(m[2])
		if end < start {
			return nil
		}
		out := make([]int, 0, end-start+1)
		for i := start; i <= end; i++ {
			out = append(out, i)
		}
		return out
	}
	if m := regexp.MustCompile(`^E(\d+)$`).FindStringSubmatch(value); len(m) == 2 {
		num, _ := strconv.Atoi(m[1])
		return []int{num}
	}
	return nil
}

func (s *IntegrationService) searchSeries(host, apiKey, name string, year int) string {
	req, _ := http.NewRequest(http.MethodGet, host+"/emby/Items", nil)
	q := req.URL.Query()
	q.Set("api_key", apiKey)
	q.Set("SearchTerm", name)
	q.Set("IncludeItemTypes", "Series")
	q.Set("Recursive", "true")
	q.Set("Fields", "ProductionYear,OriginalTitle")
	q.Set("Limit", "20")
	req.URL.RawQuery = q.Encode()

	resp, err := s.http.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()

	var data map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return ""
	}
	items, _ := data["Items"].([]any)
	nameLower := strings.ToLower(strings.TrimSpace(name))
	for _, item := range items {
		row, _ := item.(map[string]any)
		itemName := strings.ToLower(strings.TrimSpace(store.AsString(row["Name"])))
		itemOriginal := strings.ToLower(strings.TrimSpace(store.AsString(row["OriginalTitle"])))
		itemYear := store.AsInt(row["ProductionYear"])
		if (itemName == nameLower || itemOriginal == nameLower) && year > 0 && itemYear == year {
			return store.AsString(row["Id"])
		}
	}
	for _, item := range items {
		row, _ := item.(map[string]any)
		itemName := strings.ToLower(strings.TrimSpace(store.AsString(row["Name"])))
		itemOriginal := strings.ToLower(strings.TrimSpace(store.AsString(row["OriginalTitle"])))
		if itemName == nameLower || itemOriginal == nameLower {
			return store.AsString(row["Id"])
		}
	}
	return ""
}

func (s *IntegrationService) loadSeasonEpisodes(host, apiKey, seriesID string, season int) map[int]struct{} {
	req, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("%s/emby/Shows/%s/Episodes", host, seriesID), nil)
	q := req.URL.Query()
	q.Set("api_key", apiKey)
	q.Set("Season", strconv.Itoa(season))
	q.Set("Fields", "IndexNumber")
	req.URL.RawQuery = q.Encode()

	resp, err := s.http.Do(req)
	if err != nil {
		return map[int]struct{}{}
	}
	defer resp.Body.Close()

	var data map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return map[int]struct{}{}
	}
	out := map[int]struct{}{}
	items, _ := data["Items"].([]any)
	for _, item := range items {
		row, _ := item.(map[string]any)
		if idx := store.AsInt(row["IndexNumber"]); idx > 0 {
			out[idx] = struct{}{}
		}
	}
	return out
}

func (s *IntegrationService) webdavUpload(content []byte, filename string) (bool, string) {
	base := strings.TrimRight(s.store.GetSetting("webdav_url", ""), "/")
	path := strings.TrimRight(s.store.GetSetting("webdav_path", "/"), "/")
	username := s.store.GetSetting("webdav_username", "")
	password := s.store.GetSetting("webdav_password", "")
	if base == "" || username == "" {
		return false, "webdav is not configured"
	}

	req, _ := http.NewRequest(http.MethodPut, base+path+"/"+filename, bytes.NewReader(content))
	req.SetBasicAuth(username, password)
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	resp, err := s.http.Do(req)
	if err != nil {
		return false, err.Error()
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 256))

	switch resp.StatusCode {
	case http.StatusOK, http.StatusCreated, http.StatusNoContent:
		return true, "upload successful"
	default:
		return false, fmt.Sprintf("http %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
}

func (s *IntegrationService) sendTelegramMessage(token, chatID, text string) {
	body, _ := json.Marshal(map[string]any{
		"chat_id":    chatID,
		"text":       text,
		"parse_mode": "HTML",
	})
	req, _ := http.NewRequest(http.MethodPost, fmt.Sprintf("https://api.telegram.org/bot%s/sendMessage", token), bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.http.Do(req)
	if err != nil {
		log.Printf("telegram send failed: %v", err)
		return
	}
	resp.Body.Close()
}
