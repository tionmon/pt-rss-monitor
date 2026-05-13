package service

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	resolutionTags = []string{"2160p", "4K", "UHD", "1080p", "1080i", "720p", "576p", "480p"}
	sourceTags     = []string{"BluRay", "Blu-ray", "UHD Blu-ray", "UHD BluRay", "BDRip", "BRRip", "WEB-DL", "WEBRip", "WEB", "HDTV", "DVDRip", "HDDVD", "PDTV", "SDTV", "HDRip", "HC", "REMUX", "Remux"}
	codecTags      = []string{"HEVC", "H.265", "H265", "x265", "x264", "H.264", "H264", "AVC", "MPEG-2", "MPEG2", "VC-1", "VP9", "AV1", "AVS", "XviD", "DivX", "10bit", "8bit", "12bit"}
	hdrTags        = []string{"DV", "DoVi", "Dolby Vision", "HDR", "HDR10", "HDR10+", "HLG", "SDR"}
	audioTags      = []string{"TrueHD", "Atmos", "DTS-HD", "DTS-HD MA", "DTS-HD HR", "DTS-X", "DTS", "DD+", "DDP", "DD", "AAC", "FLAC", "LPCM", "PCM", "AC3", "AC-3", "EAC3", "E-AC-3", "7.1", "5.1", "2.0", "1.0", "2Audios", "3Audios", "4Audios", "8Audio"}
	extraTags      = []string{"COMPLETE", "Complete", "PROPER", "REPACK", "INTERNAL", "LIMITED", "EXTENDED", "UNRATED", "DIRECTORS.CUT", "THEATRICAL", "IMAX", "CRITERION", "3D", "HQ", "GER", "FRA", "ITA", "SPA", "JPN", "KOR", "CHN", "Native 4K", "mUHD", "DIY"}
	groupPattern   = regexp.MustCompile(`-([A-Za-z0-9@]+(?:\.[A-Za-z]+)?)$`)
	seasonPattern  = regexp.MustCompile(`\b(S\d{1,2})(E\d{1,3}(?:-?E\d{1,3})?)?\b`)
	yearPattern    = regexp.MustCompile(`(?i)(^|[^A-Za-z0-9])((?:19|20)\d{2})\b`)
)

type ParsedTitle struct {
	Name       string `json:"name"`
	Year       int    `json:"year"`
	Season     string `json:"season"`
	Episode    string `json:"episode"`
	MediaType  string `json:"media_type"`
	Resolution string `json:"resolution"`
	Source     string `json:"source"`
	Group      string `json:"group"`
}

func ParseTitle(raw string) ParsedTitle {
	title := strings.TrimSpace(raw)
	result := ParsedTitle{MediaType: "movie"}

	if m := groupPattern.FindStringSubmatchIndex(title); len(m) > 0 {
		result.Group = title[m[2]:m[3]]
		title = strings.TrimSpace(title[:m[0]])
	}

	if m := seasonPattern.FindStringSubmatch(title); len(m) > 0 {
		result.Season = strings.ToUpper(m[1])
		if len(m) > 2 {
			result.Episode = strings.ToUpper(m[2])
		}
		result.MediaType = "tv"
	}

	result.Resolution = firstMatchingTag(title, resolutionTags)
	result.Source = firstMatchingTag(title, sourceTags)

	years := yearPattern.FindAllStringSubmatchIndex(title, -1)
	if len(years) > 0 {
		yearStart, yearEnd := years[0][4], years[0][5]
		fmt.Sscanf(title[yearStart:yearEnd], "%d", &result.Year)
	}

	name := title
	if m := seasonPattern.FindStringIndex(title); m != nil {
		name = strings.TrimSpace(title[:m[0]])
	} else if len(years) > 0 {
		name = strings.TrimSpace(title[:years[0][4]])
	} else {
		for _, tag := range resolutionTags {
			re := regexp.MustCompile("(?i)" + regexp.QuoteMeta(tag))
			if loc := re.FindStringIndex(name); loc != nil {
				name = strings.TrimSpace(name[:loc[0]])
				break
			}
		}
	}

	for _, tag := range append(append(append(append([]string{}, resolutionTags...), sourceTags...), codecTags...), append(hdrTags, append(audioTags, extraTags...)...)...) {
		re := regexp.MustCompile(`(?i)\b` + regexp.QuoteMeta(tag) + `\b`)
		name = re.ReplaceAllString(name, "")
	}

	name = regexp.MustCompile(`(?i)\s+S\d+E?\d*$`).ReplaceAllString(name, "")
	name = regexp.MustCompile(`\s+(?:19|20)\d{2}$`).ReplaceAllString(name, "")
	name = regexp.MustCompile(`[._]`).ReplaceAllString(name, " ")
	name = regexp.MustCompile(`\s+`).ReplaceAllString(name, " ")
	name = strings.TrimSpace(strings.TrimRight(name, ".-_ "))
	result.Name = name

	return result
}

func FormatSize(sizeBytes int64) string {
	if sizeBytes <= 0 {
		return "未知"
	}
	units := []string{"B", "KB", "MB", "GB", "TB"}
	size := float64(sizeBytes)
	idx := 0
	for size >= 1024 && idx < len(units)-1 {
		size /= 1024
		idx++
	}
	return fmt.Sprintf("%.1f %s", size, units[idx])
}

func firstMatchingTag(title string, tags []string) string {
	for _, tag := range tags {
		re := regexp.MustCompile("(?i)" + regexp.QuoteMeta(tag))
		if re.MatchString(title) {
			return tag
		}
	}
	return ""
}
