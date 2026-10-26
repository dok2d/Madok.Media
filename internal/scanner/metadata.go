package scanner

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strconv"
	"strings"

	"github.com/dok/madok-media/internal/hdr"
)

// ──────────────── Data structures ────────────────

// AudioMetadata extracted from an audio file via ffprobe JSON.
type AudioMetadata struct {
	Title   string
	Artist  string
	Album   string
	AlbumAr string // album artist / various artists indicator
	Year    int
	Genre   string
	TrackNo int
	DiscNo  int
	Lyrics  string

	DurationSeconds float64
	Bitrate         int      // kbps average
	Format          string   // FLAC, MP3, OGG, AAC, OPUS, WAV...
	BPM             *int     // embedded BPM/TBPM tag if present
	ReplayGainTrk   *float64 // REPLAYGAIN_TRACK_GAIN in dB
	ReplayGainAlb   *float64 // REPLAYGAIN_ALBUM_GAIN in dB
	HasCover        bool     // an embedded attached picture (cover art) is present
}

// VideoInfo extracted from a video file via ffprobe.
type VideoInfo struct {
	Title          string
	Duration       float64 // seconds
	Codecs         []string
	AudioTracks    []AudioTrack
	SubtitleTracks []SubtitleTrack
	Chapters       []Chapter
}

// AudioTrack describes one audio stream inside a container.
type AudioTrack struct {
	Index     int
	Language  string // ISO 639-2/B or free-form
	Codec     string
	IsDefault bool
}

// SubtitleTrack describes one subtitle/text stream.
type SubtitleTrack struct {
	Index     int
	Language  string
	Codec     string // srt, vtt, ass, mov_text…
	IsForced  bool
	IsDefault bool
}

// Chapter represents a chapter timestamp range.
type Chapter struct {
	StartSeconds float64
	EndSeconds   float64
	Title        string
}

// ──────────────── Probe structures ────────────────

type probeResult struct {
	Format   formatInfo    `json:"format"`
	Streams  []streamInfo  `json:"streams"`
	Chapters []chapterItem `json:"chapters"`
}

type formatInfo struct {
	Name     string            `json:"format_name"`
	Duration string            `json:"duration"`
	Size     string            `json:"size"`
	BitRate  string            `json:"bit_rate"`
	TimeBase string            `json:"time_base,omitempty"`
	Tags     map[string]string `json:"tags,omitempty"`
}

type streamInfo struct {
	Index         int               `json:"index"`
	CodecType     string            `json:"codec_type"`
	CodecName     string            `json:"codec_name"`
	SampleFmt     string            `json:"sample_fmt"`
	SampleRate    string            `json:"sample_rate"`
	Channels      int               `json:"channels"`
	ChannelLayout string            `json:"channel_layout"`
	RFrameRate    string            `json:"r_frame_rate"`
	AvgFrameRate  string            `json:"avg_frame_rate"`
	Disposition   disposition       `json:"disposition"`
	Language      string            `json:"language"`
	Tags          map[string]string `json:"tags,omitempty"`
	SideDataList  []sideData        `json:"side_data_list,omitempty"`
}

// sideData is one stream side-data entry. Replay Gain values are integers in
// microbels (1/100000 dB); INT32_MIN means "unknown".
type sideData struct {
	Type      string      `json:"side_data_type"`
	TrackGain json.Number `json:"track_gain"`
	AlbumGain json.Number `json:"album_gain"`
}

type disposition struct {
	Default         int `json:"default"`
	Dubbed          int `json:"dubbed"`
	Original        int `json:"original"`
	Comment         int `json:"comment"`
	Lyrics          int `json:"lyrics"`
	Karaoke         int `json:"karaoke"`
	Forced          int `json:"forced"`
	HearingImpaired int `json:"hearing_impaired"`
	VisualImpaired  int `json:"visual_impaired"`
	CleanEffects    int `json:"clean_effects"`
	AttachedPic     int `json:"attached_pic"`
}

// chapterItem is a single chapter entry from ffprobe JSON.
type chapterItem struct {
	ID       int               `json:"id"`
	Start    int64             `json:"start"`
	End      int64             `json:"end"`
	TimeBase string            `json:"time_base"`
	Tags     map[string]string `json:"tags,omitempty"`
}

// ──────────────── Probe execution ────────────────

func probeFile(path string) (*probeResult, error) {
	// -v error (not quiet) so genuine failures surface; capture stderr separately
	// from stdout so the JSON document stays parseable.
	cmd := exec.Command("ffprobe", "-v", "error", "-print_format", "json",
		"-show_format", "-show_streams", "-show_chapters", path)

	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = "(no stderr)"
		}
		return nil, fmt.Errorf("ffprobe %s: %w [%s]", path, err, truncate(msg, 256))
	}

	var result probeResult
	if err := json.Unmarshal(out, &result); err != nil {
		return nil, fmt.Errorf("parse ffprobe JSON (%s): %w", path, err)
	}

	return &result, nil
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "…"
}

// ──────────────── Audio extraction ────────────────

// ExtractAudioTags reads all available metadata from an audio file.
func ExtractAudioTags(path string) (*AudioMetadata, error) {
	probe, err := probeFile(path)
	if err != nil {
		return nil, err
	}

	m := &AudioMetadata{}

	dur, _ := parseDuration(probe.Format.Duration)
	m.DurationSeconds = dur

	br, _ := strconv.ParseInt(probe.Format.BitRate, 10, 64)
	m.Bitrate = int(br / 1000) // bps → kbps
	m.Format = probe.Format.Name

	tags := make(map[string]string)
	for k, v := range probe.Format.Tags {
		tags[strings.ToLower(k)] = fixMojibake(v)
	}

	var primaryStream *streamInfo

	for i := range probe.Streams {
		s := &probe.Streams[i]

		if s.Disposition.AttachedPic != 0 || s.CodecType == "video" {
			m.HasCover = true // embedded cover art (APIC / FLAC picture / cover stream)
		}

		switch s.CodecType {
		case "audio":
			if primaryStream == nil {
				primaryStream = s
			}
			for k, v := range s.Tags {
				lk := strings.ToLower(k)
				if _, exists := tags[lk]; !exists {
					tags[lk] = fixMojibake(v)
				}
			}
		}
	}

	// ── Tags ──
	m.Title = tags["title"]
	m.Artist = tags["artist"]
	m.Album = tags["album"]
	m.AlbumAr = tags["album_artist"]
	m.Lyrics = tags["lyrics"]
	if m.Lyrics == "" {
		for k, v := range tags {
			if strings.HasPrefix(k, "lyrics-") || k == "unsyncedlyrics" {
				m.Lyrics = v
				break
			}
		}
	}

	yearStr := tags["date"]
	if yearStr == "" {
		yearStr = tags["originaldate"]
	}
	if yearStr != "" {
		parts := strings.SplitN(yearStr, "-", 2)
		if len(parts) > 0 {
			y, err := strconv.Atoi(strings.TrimSpace(parts[0]))
			if err == nil && y > 1900 {
				m.Year = y
			}
		}
	}

	genre := tags["genre"]
	if genre == "" {
		genre = tags["style"]
	}
	m.Genre = genre

	tn := tags["tracknumber"]
	if tn == "" {
		tn = tags["track"] // ID3v2 (mp3) / MP4 spelling
	}
	if tn != "" {
		m.TrackNo = parseTrackNumber(tn)
	}
	dn := tags["discnumber"]
	if dn == "" {
		dn = tags["disc"]
	}
	if dn != "" {
		m.DiscNo = parseDiscNumber(dn)
	}

	bpmStr := tags["tbpm"]
	if bpmStr == "" {
		bpmStr = tags["bpm"]
	}
	if bpmStr != "" {
		if b, err := strconv.ParseInt(bpmStr, 10, 32); err == nil {
			v := int(b)
			m.BPM = &v
		}
	}

	if rgTrk, ok := tags["replaygain_track_gain"]; ok {
		dB := strings.TrimSuffix(strings.TrimPrefix(rgTrk, "-inf dB"), " dB")
		if v, err := strconv.ParseFloat(dB, 64); err == nil {
			m.ReplayGainTrk = &v
		}
	}
	if rgAlb, ok := tags["replaygain_album_gain"]; ok {
		dB := strings.TrimSuffix(strings.TrimPrefix(rgAlb, "-inf dB"), " dB")
		if v, err := strconv.ParseFloat(dB, 64); err == nil {
			m.ReplayGainAlb = &v
		}
	}
	if (m.ReplayGainTrk == nil || m.ReplayGainAlb == nil) && primaryStream != nil {
		for _, sd := range primaryStream.SideDataList {
			if sd.Type != "Replay Gain" {
				continue
			}
			if m.ReplayGainTrk == nil {
				if g, ok := gainFromMicrobels(sd.TrackGain); ok {
					m.ReplayGainTrk = &g
				}
			}
			if m.ReplayGainAlb == nil {
				if g, ok := gainFromMicrobels(sd.AlbumGain); ok {
					m.ReplayGainAlb = &g
				}
			}
		}
	}

	return m, nil
}

// gainFromMicrobels converts ffprobe's Replay Gain side-data value (integer
// microbels, 1/100000 dB) to dB. INT32_MIN marks an unknown gain.
func gainFromMicrobels(n json.Number) (float64, bool) {
	v, err := n.Int64()
	if err != nil || v == -2147483648 {
		return 0, false
	}
	return float64(v) / 100000.0, true
}

// ExtractEmbeddedCover returns the bytes of the first attached picture (cover
// art) in the file, using ffmpeg to copy the embedded image stream to stdout.
// Returns (nil, nil) when there is no usable cover.
func ExtractEmbeddedCover(path string) ([]byte, error) {
	cmd := exec.Command("ffmpeg", "-v", "error", "-i", path,
		"-an", "-map", "0:v:0", "-c", "copy", "-frames:v", "1", "-f", "image2pipe", "-")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("ffmpeg cover extract %s: %w [%s]", path, err,
			truncate(strings.TrimSpace(stderr.String()), 200))
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// ExtractVideoFrame returns a single JPEG frame grabbed at atSeconds, scaled to
// at most 1280px wide — used as a video preview poster.
func ExtractVideoFrame(path string, atSeconds float64) ([]byte, error) {
	if atSeconds < 0 {
		atSeconds = 0
	}
	// HDR/Dolby Vision → SDR, иначе постер блёклый или зелёный (см. пакет hdr).
	hdrArgs, toSDR := hdr.ToSDR(hdr.Detect(context.Background(), path))
	args := append([]string{"-v", "error"}, hdrArgs...)
	args = append(args, "-ss", strconv.FormatFloat(atSeconds, 'f', 3, 64), "-i", path,
		"-frames:v", "1", "-vf", hdr.Chain("scale='min(1280,iw)':-2", toSDR), "-f", "image2", "pipe:1")
	cmd := exec.Command("ffmpeg", args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("ffmpeg frame %s: %w [%s]", path, err, truncate(strings.TrimSpace(stderr.String()), 200))
	}
	return out, nil
}

// ──────────────── Video extraction ────────────────

// ExtractVideoInfo reads metadata from a video file.
func ExtractVideoInfo(path string) (*VideoInfo, error) {
	probe, err := probeFile(path)
	if err != nil {
		return nil, err
	}

	v := &VideoInfo{}

	dur, _ := parseDuration(probe.Format.Duration)
	v.Duration = dur
	v.Title = fixMojibake(probe.Format.Tags["title"]) // ffprobe usually puts title in format.tags for MKV/MP4

	tags := make(map[string]string)
	for k, val := range probe.Format.Tags {
		tags[strings.ToLower(k)] = fixMojibake(val)
	}

	codecs := make([]string, 0)

	var tbNum, tbDen int64 = 1, 1
	chapterTB := probe.Format.TimeBase
	tbNum, tbDen = parseTimeBase(chapterTB)

	for i := range probe.Streams {
		s := &probe.Streams[i]

		switch s.CodecType {
		case "audio":
			codecs = append(codecs, s.CodecName)
			at := AudioTrack{
				Index:     s.Index,
				Codec:     s.CodecName,
				IsDefault: s.Disposition.Default != 0,
			}
			atLang := s.Language
			if atLang == "" {
				atLang = s.Tags["language"]
			}
			at.Language = atLang
			v.AudioTracks = append(v.AudioTracks, at)
		case "subtitle", "text":
			st := SubtitleTrack{
				Index:     s.Index,
				Codec:     s.CodecName,
				IsForced:  s.Disposition.Forced != 0,
				IsDefault: s.Disposition.Default != 0,
			}
			stLang := s.Language
			if stLang == "" {
				stLang = s.Tags["language"]
			}
			st.Language = stLang
			v.SubtitleTracks = append(v.SubtitleTracks, st)
		default:
			codecs = append(codecs, s.CodecName)
		}

		// Merge stream-level tags into format tag map (audio stream often has title etc.)
		for k, val := range s.Tags {
			lk := strings.ToLower(k)
			if _, exists := tags[lk]; !exists {
				tags[lk] = val
			}
		}
	}

	v.Codecs = codecs

	// Chapters — ffprobe gives start/end in time_base units.
	for _, ch := range probe.Chapters {
		chTBNum, chTBDen := tbNum, tbDen
		if ch.TimeBase != "" {
			chTBNum, chTBDen = parseTimeBase(ch.TimeBase)
		}
		// time_base is num/den seconds per tick → seconds = ticks * num / den.
		startSec := float64(ch.Start) * float64(chTBNum) / float64(chTBDen)
		var endSec float64
		if ch.End > 0 {
			endSec = float64(ch.End) * float64(chTBNum) / float64(chTBDen)
		}
		chap := Chapter{
			StartSeconds: startSec,
			EndSeconds:   endSec,
			Title:        ch.Tags["title"],
		}
		v.Chapters = append(v.Chapters, chap)
	}

	return v, nil
}

// ──────────────── Helpers ────────────────

func parseDuration(s string) (float64, error) {
	s = strings.TrimSpace(s)
	if s == "" || s == "N/A" || s == "none" {
		return 0, nil
	}

	parts := strings.SplitN(s, ".", 2)
	timePart := parts[0]
	secsParts := strings.Split(timePart, ":")

	hours := 0
	minutes := 0
	seconds := 0.0

	switch len(secsParts) {
	case 3:
		fmt.Sscanf(secsParts[0], "%d", &hours)
		fallthrough
	case 2:
		fmt.Sscanf(secsParts[len(secsParts)-2], "%d", &minutes)
		fallthrough
	default:
		fmt.Sscanf(secsParts[len(secsParts)-1], "%f", &seconds)
	}

	result := float64(hours)*3600 + float64(minutes)*60 + seconds
	if len(parts) > 1 {
		subsec, err := strconv.ParseFloat("."+parts[1], 64)
		if err == nil && subsec >= 0 && subsec < 1 {
			result += subsec
		}
	}
	return result, nil
}

func parseTrackNumber(s string) int {
	s = strings.TrimSpace(s)
	if idx := strings.IndexByte(s, '/'); idx >= 0 {
		s = s[:idx]
	}
	n, _ := strconv.Atoi(s)
	return n
}

func parseDiscNumber(s string) int {
	s = strings.TrimSpace(s)
	if idx := strings.IndexByte(s, '/'); idx >= 0 {
		s = s[:idx]
	}
	n, _ := strconv.Atoi(s)
	return n
}

func parseTimeBase(tb string) (num, den int64) {
	parts := strings.SplitN(tb, "/", 2)
	if len(parts) != 2 {
		return 1, 1 // fallback: assume unit time base
	}
	num, _ = strconv.ParseInt(parts[0], 10, 64)
	den, _ = strconv.ParseInt(parts[1], 10, 64)
	if num == 0 || den == 0 {
		return 1, 1
	}
	return num, den
}
