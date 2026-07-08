// Package convert — админский конвертер видео в целевой формат проекта.
//
// Целевой формат один (наследник ffconv): H.264 High 8-bit + AAC в MP4 с
// +faststart и mov_text-субтитрами — единственная комбинация, которая играет
// и в raw-режиме на любом устройстве, и через наш HLS-фолбэк (TS-сегменты,
// -c:v copy). Аудиодорожки выбирает админ; по умолчанию они КОПИРУЮТСЯ без
// перекодирования (максимальное качество), но дорожка, назначенная default,
// принудительно приводится к AAC, если её кодек браузеры не играют (DTS/AC3):
// raw-режим играет именно default-дорожку, остальные ходят через HLS,
// который транскодирует звук в AAC на лету. Текстовые субтитры переносятся
// ВСЕ; одну любую (включая графическую) можно вшить в видеопоток.
package convert

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"
)

// ── ffprobe ────────────────────────────────────────────────────────────────

type StreamInfo struct {
	Index    int     `json:"index"`
	Type     string  `json:"type"` // video | audio | subtitle
	Codec    string  `json:"codec"`
	Lang     string  `json:"lang,omitempty"`
	Title    string  `json:"title,omitempty"`
	Channels int     `json:"channels,omitempty"`
	Width    int     `json:"width,omitempty"`
	Height   int     `json:"height,omitempty"`
	PixFmt   string  `json:"pix_fmt,omitempty"`
	BitRate  int64   `json:"bit_rate,omitempty"`
	FPS      float64 `json:"fps,omitempty"`
	Default  bool    `json:"default"`
	// TextSub: субтитры текстовые (переносимы в mov_text); битмапные
	// (PGS/VobSub) можно только вшить в видео.
	TextSub bool `json:"text_sub"`
}

type ProbeResult struct {
	Path            string       `json:"path"`
	DurationSeconds float64      `json:"duration_seconds"`
	SizeBytes       int64        `json:"size_bytes"`
	Format          string       `json:"format"`
	Streams         []StreamInfo `json:"streams"`
}

var textSubCodecs = map[string]bool{
	"subrip": true, "srt": true, "ass": true, "ssa": true,
	"mov_text": true, "webvtt": true, "text": true, "eia_608": false,
}

// browser-safe кодеки для DEFAULT-аудиодорожки в raw-режиме.
var rawSafeAudio = map[string]bool{"aac": true, "mp3": true}

func ProbeFile(ctx context.Context, path string) (*ProbeResult, error) {
	out, err := exec.CommandContext(ctx, "ffprobe", "-v", "error",
		"-print_format", "json", "-show_format", "-show_streams", path).Output()
	if err != nil {
		return nil, fmt.Errorf("ffprobe: %w", err)
	}
	var raw struct {
		Format struct {
			Duration   string `json:"duration"`
			Size       string `json:"size"`
			FormatName string `json:"format_name"`
		} `json:"format"`
		Streams []struct {
			Index       int               `json:"index"`
			CodecType   string            `json:"codec_type"`
			CodecName   string            `json:"codec_name"`
			Channels    int               `json:"channels"`
			Width       int               `json:"width"`
			Height      int               `json:"height"`
			PixFmt      string            `json:"pix_fmt"`
			BitRate     string            `json:"bit_rate"`
			RFrameRate  string            `json:"r_frame_rate"`
			Tags        map[string]string `json:"tags"`
			Disposition struct {
				Default int `json:"default"`
			} `json:"disposition"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		return nil, fmt.Errorf("ffprobe json: %w", err)
	}
	res := &ProbeResult{Path: path, Format: raw.Format.FormatName}
	res.DurationSeconds, _ = strconv.ParseFloat(raw.Format.Duration, 64)
	res.SizeBytes, _ = strconv.ParseInt(raw.Format.Size, 10, 64)
	for _, s := range raw.Streams {
		si := StreamInfo{
			Index: s.Index, Type: s.CodecType, Codec: s.CodecName,
			Channels: s.Channels, Width: s.Width, Height: s.Height, PixFmt: s.PixFmt,
			Default: s.Disposition.Default == 1,
		}
		si.BitRate, _ = strconv.ParseInt(s.BitRate, 10, 64)
		if num, den, ok := strings.Cut(s.RFrameRate, "/"); ok {
			n, _ := strconv.ParseFloat(num, 64)
			d, _ := strconv.ParseFloat(den, 64)
			if d > 0 {
				si.FPS = n / d
			}
		}
		if s.Tags != nil {
			si.Lang = s.Tags["language"]
			si.Title = s.Tags["title"]
		}
		if s.CodecType == "subtitle" {
			si.TextSub = textSubCodecs[s.CodecName]
		}
		res.Streams = append(res.Streams, si)
	}
	return res, nil
}

// ── задание ────────────────────────────────────────────────────────────────

type AudioSel struct {
	Index   int    `json:"index"`   // глобальный индекс потока
	Mode    string `json:"mode"`    // copy (макс. качество) | aac
	Default bool   `json:"default"` // default-дорожка raw-режима
}

type Options struct {
	Encoder      string     `json:"encoder"` // libx264 | h264_nvenc
	CRF          int        `json:"crf"`
	Audio        []AudioSel `json:"audio"`
	Subs         []int      `json:"subs"`                     // текстовые сабы → mov_text
	BurnSubIndex *int       `json:"burn_sub_index,omitempty"` // вшить в видеопоток
	KeepOriginal bool       `json:"keep_original"`
}

// escapeFilterPath экранирует путь для значения filename= внутри -vf
// subtitles (уровни экранирования фильтров ffmpeg: \ ' :).
func escapeFilterPath(p string) string {
	r := strings.NewReplacer(`\`, `\\`, `'`, `\'`, `:`, `\:`, `,`, `\,`, `[`, `\[`, `]`, `\]`)
	return r.Replace(p)
}

// aacBitrate: «максимальное качество» для перекодирования — стерео 256k,
// многоканальный звук 448k (потолок пользы AAC-LC).
func aacBitrate(channels int) string {
	if channels > 2 {
		return "448k"
	}
	return "256k"
}

// BuildArgs собирает аргументы ffmpeg для задания. probe нужен, чтобы знать
// кодеки/каналы дорожек и порядковые номера субтитров для вшивания.
func BuildArgs(src, dst string, o Options, probe *ProbeResult) []string {
	byIndex := map[int]StreamInfo{}
	subOrdinal := map[int]int{} // глобальный индекс → номер среди субтитров (для si=)
	subN := 0
	for _, s := range probe.Streams {
		byIndex[s.Index] = s
		if s.Type == "subtitle" {
			subOrdinal[s.Index] = subN
			subN++
		}
	}

	args := []string{"-y", "-i", src, "-map", "0:v:0"}

	// Вшивание одной дорожки в видеопоток (для битмапных — единственный путь).
	if o.BurnSubIndex != nil {
		if ord, ok := subOrdinal[*o.BurnSubIndex]; ok {
			args = append(args, "-vf",
				fmt.Sprintf("subtitles=filename='%s':si=%d", escapeFilterPath(src), ord))
		}
	}

	// Аудио: сначала все -map (порядок = порядок выбора), затем кодеки по
	// выходным позициям. Default-дорожка обязана быть browser-safe.
	hasDefault := false
	for _, a := range o.Audio {
		if a.Default {
			hasDefault = true
		}
	}
	for n, a := range o.Audio {
		args = append(args, "-map", fmt.Sprintf("0:%d", a.Index))
		st := byIndex[a.Index]
		isDefault := a.Default || (!hasDefault && n == 0)
		mode := a.Mode
		if mode != "aac" && isDefault && !rawSafeAudio[st.Codec] {
			mode = "aac" // raw-режим играет default: DTS/AC3/FLAC там немы
		}
		if mode == "aac" {
			args = append(args, fmt.Sprintf("-c:a:%d", n), "aac",
				fmt.Sprintf("-b:a:%d", n), aacBitrate(st.Channels))
		} else {
			args = append(args, fmt.Sprintf("-c:a:%d", n), "copy")
		}
		disp := "0"
		if isDefault {
			disp = "default"
		}
		args = append(args, fmt.Sprintf("-disposition:a:%d", n), disp)
	}

	// Субтитры: переносим все выбранные ТЕКСТОВЫЕ дорожки в mov_text.
	carried := false
	for _, idx := range o.Subs {
		if st, ok := byIndex[idx]; ok && st.Type == "subtitle" && st.TextSub {
			args = append(args, "-map", fmt.Sprintf("0:%d", idx))
			carried = true
		}
	}
	if carried {
		args = append(args, "-c:s", "mov_text")
	}

	// Видео: единый целевой формат (логика ffconv), 8-bit yuv420p.
	crf := o.CRF
	if crf <= 0 {
		crf = 20
	}
	switch o.Encoder {
	case "h264_nvenc":
		args = append(args, "-c:v", "h264_nvenc", "-preset", "p6", "-tune", "hq",
			"-rc", "vbr", "-cq", strconv.Itoa(crf), "-b:v", "0",
			"-spatial-aq", "1", "-pix_fmt", "yuv420p")
	default:
		args = append(args, "-c:v", "libx264", "-preset", "slow",
			"-crf", strconv.Itoa(crf), "-profile:v", "high", "-level", "4.1",
			"-pix_fmt", "yuv420p")
	}

	args = append(args, "-movflags", "+faststart", "-progress", "pipe:1", "-nostats", dst)
	return args
}

// ── стор + воркер ──────────────────────────────────────────────────────────

type Store struct {
	pool *pgxpool.Pool
	log  *slog.Logger

	mu      sync.Mutex
	cancels map[string]context.CancelFunc

	encOnce  sync.Once
	encoders []string
}

func NewStore(pool *pgxpool.Pool, log *slog.Logger) *Store {
	return &Store{pool: pool, log: log, cancels: map[string]context.CancelFunc{}}
}

// AvailableEncoders: libx264 есть в любой сборке ffmpeg проекта; аппаратные
// определяются по факту (`ffmpeg -encoders`), чтобы UI не предлагал лишнего.
func (s *Store) AvailableEncoders() []string {
	s.encOnce.Do(func() {
		s.encoders = []string{"libx264"}
		out, err := exec.Command("ffmpeg", "-hide_banner", "-encoders").Output()
		if err != nil {
			return
		}
		for _, enc := range []string{"h264_nvenc", "h264_qsv", "h264_vaapi"} {
			if strings.Contains(string(out), " "+enc+" ") {
				s.encoders = append(s.encoders, enc)
			}
		}
	})
	return s.encoders
}

// Start запускает воркер: одно задание за раз (кодирование и так съедает
// все ядра), FIFO по created_at.
func (s *Store) Start(ctx context.Context) {
	go func() {
		// Осиротевшие running после рестарта сервера — обратно в очередь.
		_, _ = s.pool.Exec(ctx, `UPDATE convert_jobs SET status='queued', progress=0 WHERE status='running'`)
		t := time.NewTicker(2 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				s.runNext(ctx)
			}
		}
	}()
}

func (s *Store) runNext(ctx context.Context) {
	var id, src, title string
	var optsJSON []byte
	err := s.pool.QueryRow(ctx, `
		UPDATE convert_jobs SET status='running', started_at=now()
		WHERE id = (SELECT id FROM convert_jobs WHERE status='queued' ORDER BY created_at LIMIT 1)
		RETURNING id, src_path, title, opts`).Scan(&id, &src, &title, &optsJSON)
	if err != nil {
		return // очередь пуста
	}
	var opts Options
	if err := json.Unmarshal(optsJSON, &opts); err != nil {
		s.finish(ctx, id, "error", "bad options: "+err.Error(), "", 0)
		return
	}

	jobCtx, cancel := context.WithCancel(ctx)
	s.mu.Lock()
	s.cancels[id] = cancel
	s.mu.Unlock()
	defer func() {
		cancel()
		s.mu.Lock()
		delete(s.cancels, id)
		s.mu.Unlock()
	}()

	s.log.Info("convert: start", "job", id, "src", src)
	if err := s.runJob(jobCtx, id, src, opts); err != nil {
		status := "error"
		if jobCtx.Err() != nil {
			status = "cancelled"
		}
		s.log.Warn("convert: failed", "job", id, "status", status, "error", err)
		s.finish(ctx, id, status, err.Error(), "", 0)
		return
	}
}

func (s *Store) runJob(ctx context.Context, id, src string, opts Options) error {
	probe, err := ProbeFile(ctx, src)
	if err != nil {
		return err
	}
	dir := filepath.Dir(src)
	tmp := filepath.Join(dir, ".convert-"+id+".mp4")
	defer os.Remove(tmp) // после успешного rename файла уже нет — no-op

	args := BuildArgs(src, tmp, opts, probe)
	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}

	// stderr: кольцевой хвост для диагностики.
	tail := make(chan string, 1)
	go func() {
		const keep = 8 * 1024
		buf := ""
		sc := bufio.NewScanner(stderr)
		sc.Buffer(make([]byte, 64*1024), 64*1024)
		for sc.Scan() {
			buf += sc.Text() + "\n"
			if len(buf) > keep {
				buf = buf[len(buf)-keep:]
			}
		}
		tail <- buf
	}()

	// stdout: -progress pipe:1 → out_time_ms, обновляем прогресс раз в ~2с.
	go func() {
		sc := bufio.NewScanner(stdout)
		last := time.Now()
		for sc.Scan() {
			line := sc.Text()
			val, ok := strings.CutPrefix(line, "out_time_ms=")
			if !ok || probe.DurationSeconds <= 0 {
				continue
			}
			us, err := strconv.ParseFloat(val, 64)
			if err != nil || time.Since(last) < 2*time.Second {
				continue
			}
			last = time.Now()
			p := us / 1e6 / probe.DurationSeconds
			if p > 1 {
				p = 1
			}
			_, _ = s.pool.Exec(ctx, `UPDATE convert_jobs SET progress=$2 WHERE id=$1`, id, p)
		}
	}()

	err = cmd.Wait()
	logTail := <-tail
	if err != nil {
		return fmt.Errorf("ffmpeg: %w\n%s", err, logTail)
	}

	// Валидация: длительность результата в пределах 2% от исходной.
	outProbe, err := ProbeFile(ctx, tmp)
	if err != nil {
		return fmt.Errorf("output probe: %w", err)
	}
	if probe.DurationSeconds > 0 {
		diff := outProbe.DurationSeconds - probe.DurationSeconds
		if diff < 0 {
			diff = -diff
		}
		if diff > probe.DurationSeconds*0.02+1 {
			return fmt.Errorf("длительность результата %.1fs ≠ исходной %.1fs — оригинал не тронут",
				outProbe.DurationSeconds, probe.DurationSeconds)
		}
	}

	// Подмена файла: оригинал в сторону (или под замену), результат — на
	// место с расширением .mp4.
	dst := strings.TrimSuffix(src, filepath.Ext(src)) + ".mp4"
	if opts.KeepOriginal {
		if err := os.Rename(src, src+".orig"); err != nil {
			return fmt.Errorf("backup original: %w", err)
		}
	} else if dst != src {
		if err := os.Remove(src); err != nil {
			return fmt.Errorf("remove original: %w", err)
		}
	}
	if err := os.Rename(tmp, dst); err != nil {
		// вернуть оригинал, если убирали
		if opts.KeepOriginal {
			_ = os.Rename(src+".orig", src)
		}
		return fmt.Errorf("replace: %w", err)
	}

	// Каталог: путь/размер обновляем точечно, hash_head сбрасываем — сканер
	// пересчитает при следующем проходе, id и история просмотра сохраняются.
	_, _ = s.pool.Exec(ctx, `
		UPDATE video_item SET path=$2, size=$3, mtime=now(), hash_head=NULL,
			duration_seconds=$4, updated_at=now()
		WHERE id = (SELECT item_id FROM convert_jobs WHERE id=$1) AND $2 <> ''`,
		id, dst, outProbe.SizeBytes, outProbe.DurationSeconds)

	s.finish(ctx, id, "done", "", logTail, outProbe.SizeBytes)
	s.log.Info("convert: done", "job", id, "dst", dst,
		"src_bytes", probe.SizeBytes, "out_bytes", outProbe.SizeBytes)
	return nil
}

func (s *Store) finish(ctx context.Context, id, status, errMsg, logTail string, outBytes int64) {
	var e *string
	if errMsg != "" {
		e = &errMsg
	}
	_, _ = s.pool.Exec(ctx, `
		UPDATE convert_jobs SET status=$2, error=$3, log_tail=$4, out_bytes=$5,
			progress = CASE WHEN $2='done' THEN 1 ELSE progress END, finished_at=now()
		WHERE id=$1`, id, status, e, logTail, outBytes)
}

// Cancel останавливает running-задание (ffmpeg убивается через контекст)
// или помечает queued отменённым.
func (s *Store) Cancel(ctx context.Context, id string) {
	s.mu.Lock()
	cancel := s.cancels[id]
	s.mu.Unlock()
	if cancel != nil {
		cancel()
		return
	}
	_, _ = s.pool.Exec(ctx, `UPDATE convert_jobs SET status='cancelled', finished_at=now()
		WHERE id=$1 AND status='queued'`, id)
}
