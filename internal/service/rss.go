package service

import (
	"database/sql"
	"fmt"
	"log"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/mmcdole/gofeed"

	"pt-rss-monitor/internal/store"
)

type CoreService struct {
	store        *store.Store
	integrations *IntegrationService
	parser       *gofeed.Parser
}

func NewCoreService(st *store.Store, integrations *IntegrationService) *CoreService {
	return &CoreService{
		store:        st,
		integrations: integrations,
		parser:       gofeed.NewParser(),
	}
}

func (s *CoreService) FetchAndParse(sourceID int) (int, int, error) {
	source, err := s.store.QueryMap(`SELECT * FROM rss_sources WHERE id = ?`, sourceID)
	if err != nil {
		return 0, 0, err
	}
	if source == nil {
		return 0, 0, nil
	}

	feed, err := s.parser.ParseURL(store.AsString(source["url"]))
	if err != nil {
		s.integrations.Notify("rss_fail", fmt.Sprintf("RSS source <b>%s</b> parse failed: %s", store.AsString(source["name"]), err.Error()))
		return 0, 0, err
	}

	newCount := 0
	total := len(feed.Items)
	for _, item := range feed.Items {
		title := strings.TrimSpace(item.Title)
		if title == "" {
			continue
		}

		guid := strings.TrimSpace(item.GUID)
		detailURL := strings.TrimSpace(item.Link)
		downloadURL := detailURL
		size := int64(0)
		if len(item.Enclosures) > 0 {
			if item.Enclosures[0].URL != "" {
				downloadURL = item.Enclosures[0].URL
			}
			if item.Enclosures[0].Length != "" {
				if parsed, err := strconv.ParseInt(item.Enclosures[0].Length, 10, 64); err == nil {
					size = parsed
				}
			}
		}
		if guid == "" {
			guid = firstNonEmpty(downloadURL, title)
		}

		existing, err := s.store.QueryMap(`SELECT id FROM torrents WHERE guid = ?`, guid)
		if err != nil {
			return newCount, total, err
		}
		if existing != nil {
			continue
		}

		category := ""
		if len(item.Categories) > 0 {
			category = item.Categories[0]
		}

		pubDate := ""
		switch {
		case item.PublishedParsed != nil:
			pubDate = item.PublishedParsed.Format(time.RFC3339)
		case item.UpdatedParsed != nil:
			pubDate = item.UpdatedParsed.Format(time.RFC3339)
		case item.Published != "":
			pubDate = item.Published
		case item.Updated != "":
			pubDate = item.Updated
		}

		parsed := ParseTitle(title)
		if _, err := s.store.ExecResult(`
			INSERT INTO torrents (
				guid, title, parsed_name, year, season, episode, category, media_type,
				size, download_url, detail_url, source_id, site_name, pub_date, status
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'new')
		`, guid, title, parsed.Name, nullableInt(parsed.Year), nullableString(parsed.Season), nullableString(parsed.Episode), category,
			parsed.MediaType, size, downloadURL, detailURL, sourceID, firstNonEmpty(store.AsString(source["site_name"]), store.AsString(source["name"])), pubDate); err != nil {
			return newCount, total, err
		}
		newCount++
	}

	if err := s.store.Exec(`UPDATE rss_sources SET last_refresh = ?, updated_at = datetime('now') WHERE id = ?`, time.Now().Format(time.RFC3339), sourceID); err != nil {
		return newCount, total, err
	}

	if newCount > 0 {
		s.integrations.Notify("rss_success", fmt.Sprintf("RSS source <b>%s</b> updated: %d new torrents", store.AsString(source["name"]), newCount))
	}
	return newCount, total, nil
}

func (s *CoreService) RefreshAllSources() (int, error) {
	rows, err := s.store.QueryMaps(`SELECT id FROM rss_sources WHERE enabled = 1`)
	if err != nil {
		return 0, err
	}
	totalNew := 0
	for _, row := range rows {
		newCount, _, err := s.FetchAndParse(store.AsInt(row["id"]))
		if err != nil {
			log.Printf("refresh source failed: %v", err)
			continue
		}
		totalNew += newCount
	}
	if totalNew > 0 {
		if s.store.GetSetting("auto_identify", "1") == "1" {
			_, _ = s.IdentifyTorrents(0)
		}
		_, _ = s.CheckRules()
		_, _ = s.CheckSubscriptions()
	}
	return totalNew, nil
}

func (s *CoreService) ApplyIdentifyRules(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return name
	}
	rows, err := s.store.QueryMaps(`SELECT pattern, replacement FROM identify_rules WHERE enabled = 1 ORDER BY id`)
	if err != nil {
		return name
	}
	for _, row := range rows {
		pattern := store.AsString(row["pattern"])
		replacement := store.AsString(row["replacement"])
		if pattern != "" && strings.Contains(name, pattern) {
			name = strings.ReplaceAll(name, pattern, replacement)
		}
	}
	return strings.TrimSpace(name)
}

func (s *CoreService) IdentifyTorrents(limit int) (int, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.store.QueryMaps(`
		SELECT id, parsed_name, year, media_type
		FROM torrents
		WHERE tmdb_id IS NULL AND parsed_name != ''
		ORDER BY created_at DESC
		LIMIT ?
	`, limit)
	if err != nil {
		return 0, err
	}

	count := 0
	for _, row := range rows {
		searchName := s.ApplyIdentifyRules(store.AsString(row["parsed_name"]))
		result, err := s.integrations.TMDBIdentify(searchName, store.AsInt(row["year"]), store.AsString(row["media_type"]))
		if err != nil {
			log.Printf("identify failed for torrent %d: %v", store.AsInt(row["id"]), err)
			continue
		}
		if result == nil {
			_ = s.store.Exec(`UPDATE torrents SET status = 'unidentified', updated_at = datetime('now') WHERE id = ?`, store.AsInt(row["id"]))
			continue
		}
		if err := s.store.Exec(`
			UPDATE torrents SET
				tmdb_id = ?, tmdb_type = ?, poster_url = ?, backdrop_url = ?,
				rating = ?, overview = ?, original_title = ?, status = 'identified',
				updated_at = datetime('now')
			WHERE id = ?
		`, result.TMDBID, result.TMDBType, result.PosterURL, result.BackdropURL, result.Rating, result.Overview, result.OriginalTitle, store.AsInt(row["id"])); err != nil {
			return count, err
		}
		count++
	}
	return count, nil
}

func (s *CoreService) CheckRules() (int, error) {
	rules, err := s.store.QueryMaps(`SELECT * FROM download_rules WHERE enabled = 1 ORDER BY id`)
	if err != nil {
		return 0, err
	}
	if len(rules) == 0 {
		return 0, nil
	}

	torrents, err := s.store.QueryMaps(`
		SELECT * FROM torrents
		WHERE status IN ('new', 'identified')
		ORDER BY created_at DESC
	`)
	if err != nil {
		return 0, err
	}

	downloaded := 0
	for _, torrent := range torrents {
		for _, rule := range rules {
			if !matchRule(torrent, rule) {
				continue
			}
			qb, err := s.integrations.QBClientForTorrent(0, torrent)
			if err != nil {
				s.integrations.Notify("rule_fail", fmt.Sprintf("Rule download failed: <b>%s</b>\n%s", firstNonEmpty(store.AsString(torrent["parsed_name"]), store.AsString(torrent["title"])), err.Error()))
				break
			}
			ok, msg := qb.AddTorrentURL(store.AsString(torrent["download_url"]), store.AsString(rule["save_path"]), store.AsString(rule["qb_category"]))
			if ok {
				downloaded++
				_ = s.store.Exec(`UPDATE torrents SET status = 'downloaded', updated_at = datetime('now') WHERE id = ?`, store.AsInt(torrent["id"]))
				s.integrations.Notify("rule_success", fmt.Sprintf("Rule download: <b>%s</b>\nRule: %s", firstNonEmpty(store.AsString(torrent["parsed_name"]), store.AsString(torrent["title"])), store.AsString(rule["name"])))
			} else {
				s.integrations.Notify("rule_fail", fmt.Sprintf("Rule download failed: <b>%s</b>\n%s", firstNonEmpty(store.AsString(torrent["parsed_name"]), store.AsString(torrent["title"])), msg))
			}
			break
		}
	}
	return downloaded, nil
}

func (s *CoreService) CheckSubscriptions() (int, error) {
	defer s.integrations.ClearEmbyCache()

	subs, err := s.store.QueryMaps(`SELECT * FROM subscriptions WHERE enabled = 1 ORDER BY id`)
	if err != nil {
		return 0, err
	}
	if len(subs) == 0 {
		return 0, nil
	}

	subMap := map[string]map[string]any{}
	for _, sub := range subs {
		subMap[subscriptionKey(store.AsInt(sub["tmdb_id"]), store.AsString(sub["tmdb_type"]))] = sub
	}

	torrents, err := s.store.QueryMaps(`
		SELECT * FROM torrents
		WHERE status IN ('new', 'identified')
		  AND tmdb_id IS NOT NULL
		ORDER BY created_at DESC
	`)
	if err != nil {
		return 0, err
	}

	episodesCache := map[int]map[string]struct{}{}
	downloaded := 0

	for _, torrent := range torrents {
		key := subscriptionKey(store.AsInt(torrent["tmdb_id"]), firstNonEmpty(store.AsString(torrent["tmdb_type"]), store.AsString(torrent["media_type"])))
		sub := subMap[key]
		if sub == nil {
			continue
		}
		if !matchSubscription(torrent, sub) {
			continue
		}

		epKey := buildEpisodeKey(torrent)
		subID := store.AsInt(sub["id"])
		if epKey != "" {
			if episodesCache[subID] == nil {
				episodesCache[subID] = csvSet(store.AsString(sub["downloaded_episodes"]))
			}
			if _, exists := episodesCache[subID][epKey]; exists {
				continue
			}
		}

		if store.AsString(sub["tmdb_type"]) == "tv" && epKey != "" && s.integrations.CheckEpisodeExists(store.AsString(torrent["parsed_name"]), store.AsInt(torrent["year"]), store.AsString(torrent["season"]), store.AsString(torrent["episode"])) {
			continue
		}
		if store.AsString(sub["tmdb_type"]) == "movie" && s.integrations.CheckMovieExists(store.AsString(torrent["parsed_name"]), store.AsInt(torrent["year"])) {
			continue
		}

		qbClientID := store.AsInt(sub["qb_client_id"])
		qb, err := s.integrations.QBClientForTorrent(qbClientID, torrent)
		if err != nil {
			s.integrations.Notify("sub_fail", fmt.Sprintf("Subscription download failed: <b>%s</b>\n%s", firstNonEmpty(store.AsString(torrent["parsed_name"]), store.AsString(torrent["title"])), err.Error()))
			continue
		}
		ok, msg := qb.AddTorrentURL(store.AsString(torrent["download_url"]), store.AsString(sub["save_path"]), store.AsString(sub["qb_category"]))
		if !ok {
			s.integrations.Notify("sub_fail", fmt.Sprintf("Subscription download failed: <b>%s</b>\n%s", firstNonEmpty(store.AsString(torrent["parsed_name"]), store.AsString(torrent["title"])), msg))
			continue
		}

		downloaded++
		_ = s.store.Exec(`UPDATE torrents SET status = 'downloaded', updated_at = datetime('now') WHERE id = ?`, store.AsInt(torrent["id"]))
		_ = s.store.Exec(`UPDATE subscriptions SET downloaded_count = downloaded_count + 1, updated_at = datetime('now') WHERE id = ?`, subID)
		if epKey != "" {
			if episodesCache[subID] == nil {
				episodesCache[subID] = map[string]struct{}{}
			}
			episodesCache[subID][epKey] = struct{}{}
			_ = s.store.Exec(`UPDATE subscriptions SET downloaded_episodes = ? WHERE id = ?`, setToSortedCSV(episodesCache[subID]), subID)
		}

		s.integrations.Notify("sub_success", fmt.Sprintf("Subscription download: <b>%s</b>\nSubscription: %s", firstNonEmpty(store.AsString(torrent["parsed_name"]), store.AsString(torrent["title"])), store.AsString(sub["title"])))

		if store.AsString(sub["tmdb_type"]) == "movie" {
			_ = s.store.Exec(`UPDATE subscriptions SET enabled = 0, updated_at = datetime('now') WHERE id = ?`, subID)
			delete(subMap, key)
		}
	}

	return downloaded, nil
}

func (s *CoreService) AddSubscriptionFromTMDB(result TMDBResult, extra map[string]any) (int64, error) {
	existing, err := s.store.QueryMap(`SELECT id FROM subscriptions WHERE tmdb_id = ? AND tmdb_type = ?`, result.TMDBID, result.TMDBType)
	if err != nil {
		return 0, err
	}
	if existing != nil {
		return 0, fmt.Errorf("subscription already exists")
	}

	if extra == nil {
		extra = map[string]any{}
	}
	defaults := map[string]string{
		"resolution_filter": s.store.GetSetting("sub_default_resolution", ""),
		"codec_filter":      s.store.GetSetting("sub_default_codec", ""),
		"source_filter":     s.store.GetSetting("sub_default_source", ""),
		"group_filter":      s.store.GetSetting("sub_default_group", ""),
		"site_filter":       s.store.GetSetting("sub_default_site", ""),
		"save_path":         s.store.GetSetting("sub_default_save_path", ""),
		"qb_category":       s.store.GetSetting("sub_default_qb_category", ""),
	}
	for key, value := range extra {
		defaults[key] = store.AsString(value)
	}

	res, err := s.store.ExecResult(`
		INSERT INTO subscriptions (
			tmdb_id, tmdb_type, title, original_title, poster_url, backdrop_url, rating, overview, year,
			resolution_filter, codec_filter, source_filter, group_filter, site_filter, season_filter,
			save_path, qb_category, qb_client_id
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, result.TMDBID, result.TMDBType, result.Title, result.OriginalTitle, result.PosterURL, result.BackdropURL, result.Rating, result.Overview, result.Year,
		defaults["resolution_filter"], defaults["codec_filter"], defaults["source_filter"], defaults["group_filter"], defaults["site_filter"], defaults["season_filter"],
		defaults["save_path"], defaults["qb_category"], nullableInt(store.AsInt(extra["qb_client_id"])))
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *CoreService) DownloadTorrentByID(torrentID int, savePath, category string) (bool, string, error) {
	torrent, err := s.store.QueryMap(`SELECT * FROM torrents WHERE id = ?`, torrentID)
	if err != nil {
		return false, "", err
	}
	if torrent == nil {
		return false, "torrent not found", nil
	}
	qb, err := s.integrations.QBClientForTorrent(0, torrent)
	if err != nil {
		return false, "", err
	}
	ok, msg := qb.AddTorrentURL(store.AsString(torrent["download_url"]), savePath, category)
	if ok {
		_ = s.store.Exec(`UPDATE torrents SET status = 'downloaded', updated_at = datetime('now') WHERE id = ?`, torrentID)
	}
	return ok, msg, nil
}

func (s *CoreService) IdentifySingle(torrentID int, name string, year int, mediaType string) (map[string]any, error) {
	torrent, err := s.store.QueryMap(`SELECT * FROM torrents WHERE id = ?`, torrentID)
	if err != nil {
		return nil, err
	}
	if torrent == nil {
		return nil, sql.ErrNoRows
	}
	if strings.TrimSpace(name) == "" {
		name = store.AsString(torrent["parsed_name"])
	}
	if year == 0 {
		year = store.AsInt(torrent["year"])
	}
	if mediaType == "" {
		mediaType = store.AsString(torrent["media_type"])
	}

	name = s.ApplyIdentifyRules(name)
	result, err := s.integrations.TMDBIdentify(name, year, mediaType)
	if err != nil {
		return nil, err
	}
	if result == nil {
		_ = s.store.Exec(`UPDATE torrents SET status = 'unidentified', updated_at = datetime('now') WHERE id = ?`, torrentID)
		return map[string]any{"success": false, "message": "tmdb match not found"}, nil
	}
	if err := s.store.Exec(`
		UPDATE torrents SET
			tmdb_id = ?, tmdb_type = ?, poster_url = ?, backdrop_url = ?, rating = ?, overview = ?,
			original_title = ?, status = 'identified', updated_at = datetime('now')
		WHERE id = ?
	`, result.TMDBID, result.TMDBType, result.PosterURL, result.BackdropURL, result.Rating, result.Overview, result.OriginalTitle, torrentID); err != nil {
		return nil, err
	}
	return map[string]any{"success": true, "result": result}, nil
}

func matchRule(torrent, rule map[string]any) bool {
	if keyword := store.AsString(rule["keyword"]); keyword != "" {
		if !multiContains(store.AsString(torrent["title"]), keyword) && !multiContains(store.AsString(torrent["parsed_name"]), keyword) {
			return false
		}
	}
	if !fieldEqualsCSV(store.AsString(torrent["category"]), store.AsString(rule["category_filter"])) {
		return false
	}
	if minRating := store.AsFloat(rule["min_rating"]); minRating > 0 && store.AsFloat(torrent["rating"]) < minRating {
		return false
	}
	if !fieldContainsCSV(store.AsString(torrent["title"]), store.AsString(rule["resolution_filter"])) {
		return false
	}
	if !fieldEqualsCSV(store.AsString(torrent["site_name"]), store.AsString(rule["site_filter"])) {
		return false
	}
	if mediaType := store.AsString(rule["media_type_filter"]); mediaType != "" && mediaType != store.AsString(torrent["media_type"]) {
		return false
	}
	if !fieldEqualsCSV(strconv.Itoa(store.AsInt(torrent["source_id"])), store.AsString(rule["source_id_filter"])) {
		return false
	}
	sizeGB := float64(store.AsInt(torrent["size"])) / (1024 * 1024 * 1024)
	if minSize := store.AsFloat(rule["size_min"]); minSize > 0 && sizeGB < minSize {
		return false
	}
	if maxSize := store.AsFloat(rule["size_max"]); maxSize > 0 && sizeGB > maxSize {
		return false
	}
	return true
}

func matchSubscription(torrent, sub map[string]any) bool {
	title := store.AsString(torrent["title"])
	if !fieldContainsCSV(title, store.AsString(sub["resolution_filter"])) {
		return false
	}
	if !fieldContainsCSV(title, store.AsString(sub["codec_filter"])) {
		return false
	}
	if !fieldContainsCSV(title, store.AsString(sub["source_filter"])) {
		return false
	}
	if groupFilter := store.AsString(sub["group_filter"]); groupFilter != "" {
		group := strings.ToLower(ParseTitle(title).Group)
		if group == "" || !fieldEqualsCSV(group, groupFilter) {
			return false
		}
	}
	if !fieldEqualsCSV(store.AsString(torrent["site_name"]), store.AsString(sub["site_filter"])) {
		return false
	}
	if seasonFilter := store.AsString(sub["season_filter"]); seasonFilter != "" {
		season := strings.ToUpper(store.AsString(torrent["season"]))
		if season != "" && !fieldEqualsCSV(season, seasonFilter) {
			return false
		}
	}
	return true
}

func buildEpisodeKey(torrent map[string]any) string {
	season := strings.ToUpper(store.AsString(torrent["season"]))
	episode := strings.ToUpper(store.AsString(torrent["episode"]))
	switch {
	case season != "" && episode != "":
		return season + episode
	case episode != "":
		return episode
	default:
		return ""
	}
}

func csvSet(value string) map[string]struct{} {
	out := map[string]struct{}{}
	for _, item := range strings.Split(value, ",") {
		item = strings.TrimSpace(item)
		if item != "" {
			out[item] = struct{}{}
		}
	}
	return out
}

func setToSortedCSV(values map[string]struct{}) string {
	items := make([]string, 0, len(values))
	for item := range values {
		items = append(items, item)
	}
	sort.Strings(items)
	return strings.Join(items, ",")
}

func subscriptionKey(tmdbID int, tmdbType string) string {
	return fmt.Sprintf("%d|%s", tmdbID, tmdbType)
}

func fieldContainsCSV(value, csv string) bool {
	csv = strings.TrimSpace(csv)
	if csv == "" {
		return true
	}
	value = strings.ToLower(value)
	for _, item := range strings.Split(csv, ",") {
		item = strings.ToLower(strings.TrimSpace(item))
		if item != "" && strings.Contains(value, item) {
			return true
		}
	}
	return false
}

func fieldEqualsCSV(value, csv string) bool {
	csv = strings.TrimSpace(csv)
	if csv == "" {
		return true
	}
	value = strings.ToLower(strings.TrimSpace(value))
	for _, item := range strings.Split(csv, ",") {
		item = strings.ToLower(strings.TrimSpace(item))
		if item != "" && item == value {
			return true
		}
	}
	return false
}

func multiContains(value, csv string) bool {
	csv = strings.TrimSpace(csv)
	if csv == "" {
		return true
	}
	value = strings.ToLower(value)
	for _, item := range strings.Split(csv, ",") {
		item = strings.ToLower(strings.TrimSpace(item))
		if item != "" && strings.Contains(value, item) {
			return true
		}
	}
	return false
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func nullableInt(value int) any {
	if value == 0 {
		return nil
	}
	return value
}

func nullableString(value string) any {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	return value
}
