// Оффлайн-конвертация для мобильного клиента: телефон присылает свой профиль
// (максимальная высота экрана, поддержка HEVC) и настройки (языки дорожек),
// сервер пережимает видео в компактный MKV: видео с минимальными потерями
// (CRF), выбранные аудиодорожки — стерео AAC, субтитры/шрифты/главы — ВСЕ и
// как есть. Готовый файл клиент забирает в свой кэш и удаляет задание.
//
// Задания живут в памяти (рестарт сервера = клиент создаст заново), файлы —
// во временном каталоге с уборкой по TTL.
package convert

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"bufio"

	"github.com/go-chi/chi/v5"

	"github.com/dok/madok-media/internal/auth"
)

type offlineJob struct {
	ID       string  `json:"id"`
	UID      string  `json:"-"`
	ItemID   string  `json:"item_id"`
	Status   string  `json:"status"` // queued | running | done | error
	Progress float64 `json:"progress"`
	Error    string  `json:"error,omitempty"`
	OutBytes int64   `json:"out_bytes,omitempty"`
	// Original: перекодирование не понадобилось — отдаётся исходный файл
	// медиатеки (удалять его при уборке задания НЕЛЬЗЯ).
	Original bool `json:"original,omitempty"`

	outPath string
	created time.Time
	cancel  context.CancelFunc
}

type offlineReq struct {
	ItemID     string   `json:"item_id"`
	MaxHeight  int      `json:"max_height"`
	HEVC       bool     `json:"hevc"`
	AudioLangs []string `json:"audio_langs"`
}

const offlineTTL = 24 * time.Hour

// offlineStallTimeout: столько времени без продвижения позиции кодирования —
// зависание; даже самый медленный CPU-кодек продвигается на порядки быстрее.
const offlineStallTimeout = 10 * time.Minute

func newID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func offlineDir() string { return filepath.Join(os.TempDir(), "madok-offline") }

func ouid(r *http.Request) string {
	id, _ := auth.UserFromContext(r.Context())
	return id
}

// UserRoutes — пользовательские (не админские) маршруты оффлайн-конвертации.
// Вызывающий оборачивает RequireAuth.
func (s *Store) UserRoutes(r chi.Router) {
	r.Post("/api/v1/video/offline-jobs", s.handleOfflineCreate)
	r.Get("/api/v1/video/offline-jobs/{id}", s.handleOfflineStatus)
	r.Get("/api/v1/video/offline-jobs/{id}/file", s.handleOfflineFile)
	r.Delete("/api/v1/video/offline-jobs/{id}", s.handleOfflineDelete)
}

func (s *Store) offlineInit() {
	s.ojOnce.Do(func() {
		s.ojobs = map[string]*offlineJob{}
		s.ojCh = make(chan string, 64)
		// Задания живут в памяти, а каталог — том (переживает пересоздание
		// контейнера): файлы прошлого запуска никому не принадлежат — убираем.
		_ = os.RemoveAll(offlineDir())
		_ = os.MkdirAll(offlineDir(), 0o755)
		go s.offlineWorker()
		go s.offlineJanitor()
	})
}

func (s *Store) handleOfflineCreate(w http.ResponseWriter, r *http.Request) {
	s.offlineInit()
	uid := ouid(r)
	var req offlineReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ItemID == "" {
		writeErr(w, http.StatusBadRequest, "invalid_request", "item_id required")
		return
	}
	var path string
	err := s.pool.QueryRow(r.Context(),
		`SELECT path FROM video_item WHERE id=$1 AND deleted_at IS NULL`, req.ItemID).Scan(&path)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "video not found")
		return
	}

	s.ojMu.Lock()
	// Идемпотентность: у клиента возобновляемая очередь — повторный запрос
	// того же видео возвращает уже идущее/готовое задание, а не второе.
	for _, j := range s.ojobs {
		if j.UID == uid && j.ItemID == req.ItemID && j.Status != "error" {
			s.ojMu.Unlock()
			writeJSON(w, http.StatusOK, j)
			return
		}
	}
	pending := 0
	for _, j := range s.ojobs {
		if j.UID == uid && (j.Status == "queued" || j.Status == "running") {
			pending++
		}
	}
	if pending >= 16 {
		s.ojMu.Unlock()
		writeErr(w, http.StatusTooManyRequests, "too_many_jobs", "слишком много заданий в очереди")
		return
	}
	job := &offlineJob{
		ID: newID(), UID: uid, ItemID: req.ItemID, Status: "queued", created: time.Now(),
	}
	s.ojobs[job.ID] = job
	s.ojMu.Unlock()

	// Параметры задания кладём рядом с job через замыкание очереди: воркер
	// прочитает их из ojParams.
	s.ojMu.Lock()
	if s.ojParams == nil {
		s.ojParams = map[string]offlineParams{}
	}
	s.ojParams[job.ID] = offlineParams{Src: path, Req: req}
	s.ojMu.Unlock()

	select {
	case s.ojCh <- job.ID:
	default:
		s.ojMu.Lock()
		job.Status = "error"
		job.Error = "очередь конвертации переполнена"
		s.ojMu.Unlock()
		writeErr(w, http.StatusServiceUnavailable, "queue_full", "очередь конвертации переполнена")
		return
	}
	// Снимок под локом: воркер мог уже начать писать job.Progress/Status.
	s.ojMu.Lock()
	snap := *job
	s.ojMu.Unlock()
	writeJSON(w, http.StatusOK, snap)
}

type offlineParams struct {
	Src string
	Req offlineReq
}

// offlineByID возвращает живой указатель на задание (для delete/cancel).
// Держи ojMu при чтении/записи его полей — воркер и горутина прогресса
// пишут их конкурентно.
func (s *Store) offlineByID(w http.ResponseWriter, r *http.Request) *offlineJob {
	s.offlineInit()
	s.ojMu.Lock()
	defer s.ojMu.Unlock()
	j := s.ojobs[chi.URLParam(r, "id")]
	if j == nil || j.UID != ouid(r) {
		writeErr(w, http.StatusNotFound, "not_found", "job not found")
		return nil
	}
	return j
}

// offlineSnapshot копирует задание ПО ЗНАЧЕНИЮ под локом — чтобы читатели
// (status/file) сериализовали/читали поля без гонки с воркером, который
// пишет job.Progress/Status под тем же ojMu.
func (s *Store) offlineSnapshot(w http.ResponseWriter, r *http.Request) (offlineJob, bool) {
	s.offlineInit()
	s.ojMu.Lock()
	defer s.ojMu.Unlock()
	j := s.ojobs[chi.URLParam(r, "id")]
	if j == nil || j.UID != ouid(r) {
		writeErr(w, http.StatusNotFound, "not_found", "job not found")
		return offlineJob{}, false
	}
	return *j, true
}

func (s *Store) handleOfflineStatus(w http.ResponseWriter, r *http.Request) {
	if snap, ok := s.offlineSnapshot(w, r); ok {
		writeJSON(w, http.StatusOK, snap)
	}
}

func (s *Store) handleOfflineFile(w http.ResponseWriter, r *http.Request) {
	snap, ok := s.offlineSnapshot(w, r)
	if !ok {
		return
	}
	if snap.Status != "done" || snap.outPath == "" {
		writeErr(w, http.StatusConflict, "not_ready", "конвертация не завершена")
		return
	}
	if !snap.Original {
		w.Header().Set("Content-Type", "video/x-matroska")
	} // оригинал: тип по расширению файла определит ServeFile
	http.ServeFile(w, r, snap.outPath)
}

func (s *Store) handleOfflineDelete(w http.ResponseWriter, r *http.Request) {
	j := s.offlineByID(w, r)
	if j == nil {
		return
	}
	s.ojMu.Lock()
	if j.cancel != nil {
		j.cancel()
	}
	keep := j.Original // оригинал медиатеки не трогаем!
	id := j.ID
	delete(s.ojobs, j.ID)
	delete(s.ojParams, j.ID)
	s.ojMu.Unlock()
	// Удаляем по КОНВЕНЦИИ пути, а не по job.outPath: при удалении только что
	// завершённого задания outPath мог быть ещё не записан воркером — тогда
	// файл-сирота оставался навсегда (janitor обходит только активные job).
	// Оригинал (keep) лежит вне offlineDir и здесь не трогается.
	if !keep {
		_ = os.Remove(filepath.Join(offlineDir(), id+".mkv"))
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// offlineWorker — одно задание за раз: кодирование и так занимает все ядра,
// а очередь администратора работает независимо.
func (s *Store) offlineWorker() {
	for id := range s.ojCh {
		s.ojMu.Lock()
		job := s.ojobs[id]
		params, ok := s.ojParams[id]
		s.ojMu.Unlock()
		if job == nil || !ok {
			continue // удалили, пока ждало очереди
		}
		ctx, cancel := context.WithCancel(context.Background())
		s.ojMu.Lock()
		job.Status = "running"
		job.cancel = cancel
		s.ojMu.Unlock()
		err := s.runOffline(ctx, job, params)
		cancel()
		s.ojMu.Lock()
		if _, still := s.ojobs[id]; still {
			if err != nil {
				job.Status = "error"
				job.Error = err.Error()
				s.log.Warn("offline convert: failed", "job", id, "error", err)
			} else {
				job.Status = "done"
				job.Progress = 1
			}
		}
		s.ojMu.Unlock()
	}
}

// pickOfflineEncoder: NVENC (отдельный аппаратный блок GPU — LLM на
// CUDA-ядрах не мешает), если ffmpeg его умеет и он недавно не падал;
// иначе CPU-кодек.
func (s *Store) pickOfflineEncoder(hevc bool) string {
	s.ojMu.Lock()
	nvencOK := time.Now().UnixNano() > s.nvencFailUntil
	s.ojMu.Unlock()
	if nvencOK {
		if hevc && s.hasEncoder("hevc_nvenc") {
			return "hevc_nvenc"
		}
		if s.hasEncoder("h264_nvenc") {
			return "h264_nvenc"
		}
	}
	if hevc && s.hasEncoder("libx265") {
		return "libx265"
	}
	return "libx264"
}

func (s *Store) runOffline(ctx context.Context, job *offlineJob, p offlineParams) error {
	probe, err := ProbeFile(ctx, p.Src)
	if err != nil {
		return err
	}
	// Перекодировать имеет смысл, только если видео ЗАМЕТНО крупнее экрана
	// (короткая сторона ≥ 1.3× экранной): почти совпадающие размеры — CRF
	// жуёт уже сжатое часами ради ничего. Тогда отдаём оригинал как есть.
	if p.Req.MaxHeight > 0 {
		attached := map[string]bool{"mjpeg": true, "png": true, "bmp": true, "gif": true}
		short := 0
		for _, st := range probe.Streams {
			if st.Type == "video" && !attached[st.Codec] && st.Width > 0 && st.Height > 0 {
				short = st.Height
				if st.Width < st.Height { // вертикальное видео
					short = st.Width
				}
				break
			}
		}
		if short > 0 && short*10 < p.Req.MaxHeight*13 {
			s.ojMu.Lock()
			job.outPath = p.Src
			job.Original = true
			job.OutBytes = probe.SizeBytes
			job.Progress = 1
			s.ojMu.Unlock()
			s.log.Info("offline convert: без перекодирования — разрешение близко к экрану",
				"job", job.ID, "video_short", short, "screen_short", p.Req.MaxHeight)
			return nil
		}
	}

	dst := filepath.Join(offlineDir(), job.ID+".mkv")
	encoder := s.pickOfflineEncoder(p.Req.HEVC)
	err = s.runOfflineFfmpeg(ctx, job, probe, p, dst, encoder)
	if err != nil && strings.Contains(encoder, "nvenc") && ctx.Err() == nil {
		// NVENC не завёлся (нет GPU в контейнере, VRAM съедена LLM…) —
		// тихий фолбэк на CPU и кулдаун, чтобы не биться каждым заданием.
		s.log.Warn("offline convert: NVENC недоступен, откат на CPU", "job", job.ID, "error", err)
		s.ojMu.Lock()
		s.nvencFailUntil = time.Now().Add(10 * time.Minute).UnixNano()
		job.Progress = 0
		s.ojMu.Unlock()
		cpu := "libx264"
		if p.Req.HEVC && s.hasEncoder("libx265") {
			cpu = "libx265"
		}
		err = s.runOfflineFfmpeg(ctx, job, probe, p, dst, cpu)
	}
	return err
}

func (s *Store) runOfflineFfmpeg(
	ctx context.Context, job *offlineJob, probe *ProbeResult,
	p offlineParams, dst, encoder string,
) error {
	args := BuildOfflineArgs(p.Src, dst, probe, p.Req.MaxHeight, encoder, p.Req.AudioLangs)
	s.log.Info("offline convert: start", "job", job.ID, "src", p.Src, "encoder", encoder)

	// nice 19: оффлайн-конвертация — фоновая пакетная работа; под нагрузкой
	// она должна уступать CPU серверу (обслуживание API/стриминга), а на
	// простое nice ничего не замедляет. nice заменяет себя ffmpeg'ом через
	// exec (PID тот же), так что отмена ctx убивает именно ffmpeg.
	cmd := exec.CommandContext(ctx, "nice", append([]string{"-n", "19", "ffmpeg"}, args...)...)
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
	// Сторож зависания: ffmpeg жив, но позиция кодирования не движется
	// (драйвер GPU встал, сетевой диск замер) — убиваем процесс, иначе
	// задание висит «running» вечно и клиент ждёт всю ночь. Бьётся только
	// ПРОДВИЖЕНИЕ out_time_ms: ffmpeg шлёт прогресс раз в ~полсекунды даже
	// стоя на месте, так что «есть строки» ≠ «есть работа».
	var lastAdvance atomic.Int64
	lastAdvance.Store(time.Now().UnixNano())
	var stalled atomic.Bool
	stallStop := make(chan struct{})
	defer close(stallStop)
	go func() {
		t := time.NewTicker(30 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-stallStop:
				return
			case <-t.C:
				if time.Since(time.Unix(0, lastAdvance.Load())) > offlineStallTimeout {
					stalled.Store(true)
					_ = cmd.Process.Kill()
					return
				}
			}
		}
	}()
	tail := make(chan string, 1)
	go func() {
		const keep = 4 * 1024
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
	go func() {
		sc := bufio.NewScanner(stdout)
		for sc.Scan() {
			val, ok := strings.CutPrefix(sc.Text(), "out_time_ms=")
			if !ok || probe.DurationSeconds <= 0 {
				continue
			}
			us, err := strconv.ParseFloat(val, 64)
			if err != nil {
				continue
			}
			pr := us / 1e6 / probe.DurationSeconds
			if pr > 1 {
				pr = 1
			}
			s.ojMu.Lock()
			if pr > job.Progress {
				job.Progress = pr
				lastAdvance.Store(time.Now().UnixNano())
			}
			s.ojMu.Unlock()
		}
	}()
	err = cmd.Wait()
	logTail := <-tail
	if stalled.Load() {
		_ = os.Remove(dst)
		return fmt.Errorf("конвертация зависла: нет прогресса %s, процесс убит", offlineStallTimeout)
	}
	if err != nil {
		_ = os.Remove(dst)
		return fmt.Errorf("ffmpeg: %w\n%s", err, logTail)
	}
	info, err := os.Stat(dst)
	if err != nil || info.Size() == 0 {
		return fmt.Errorf("пустой результат конвертации")
	}
	s.ojMu.Lock()
	job.outPath = dst
	job.OutBytes = info.Size()
	s.ojMu.Unlock()
	s.log.Info("offline convert: done", "job", job.ID,
		"src_bytes", probe.SizeBytes, "out_bytes", info.Size())
	return nil
}

func (s *Store) offlineJanitor() {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for range t.C {
		s.ojMu.Lock()
		for id, j := range s.ojobs {
			if time.Since(j.created) > offlineTTL && j.Status != "running" {
				if j.outPath != "" && !j.Original { // оригинал медиатеки не трогаем
					_ = os.Remove(j.outPath)
				}
				delete(s.ojobs, id)
				delete(s.ojParams, id)
			}
		}
		s.ojMu.Unlock()
	}
}

// hasEncoder — есть ли кодек в сборке ffmpeg сервера (кэшируется).
func (s *Store) hasEncoder(name string) bool {
	s.encListOnce.Do(func() {
		out, err := exec.Command("ffmpeg", "-hide_banner", "-encoders").Output()
		if err == nil {
			s.encList = string(out)
		}
	})
	return strings.Contains(s.encList, " "+name+" ")
}

// matchLang: rus/ru, eng/en — сравнение по общему префиксу (мин. 2 символа).
func matchLang(streamLang, want string) bool {
	a := strings.ToLower(strings.TrimSpace(streamLang))
	b := strings.ToLower(strings.TrimSpace(want))
	if a == "" || b == "" {
		return false
	}
	n := 2
	if len(a) < n || len(b) < n {
		return a == b
	}
	return a[:n] == b[:n]
}

// selectOfflineAudio — глобальные индексы дорожек по списку языков; ничего не
// совпало (или языки не заданы) → default-дорожка либо первая.
func selectOfflineAudio(probe *ProbeResult, langs []string) []int {
	var sel []int
	for _, want := range langs {
		for _, st := range probe.Streams {
			if st.Type != "audio" || !matchLang(st.Lang, want) {
				continue
			}
			dup := false
			for _, i := range sel {
				if i == st.Index {
					dup = true
				}
			}
			if !dup {
				sel = append(sel, st.Index)
			}
		}
	}
	if len(sel) > 0 {
		return sel
	}
	first := -1
	for _, st := range probe.Streams {
		if st.Type != "audio" {
			continue
		}
		if first < 0 {
			first = st.Index
		}
		if st.Default {
			return []int{st.Index}
		}
	}
	if first >= 0 {
		return []int{first}
	}
	return nil
}

// cpuEncodeThreads — потолок потоков CPU-кодирования: половина ядер, минимум 1.
func cpuEncodeThreads() int {
	if n := runtime.NumCPU() / 2; n > 1 {
		return n
	}
	return 1
}

// BuildOfflineArgs — компактный MKV под профиль телефона: даунскейл до высоты
// экрана, CRF-кодирование, выбранные аудио → стерео AAC, субтитры/шрифты/главы
// переносятся все без изменений.
func BuildOfflineArgs(src, dst string, probe *ProbeResult, maxHeight int, encoder string, langs []string) []string {
	args := []string{"-y", "-i", src, "-map", "0:v:0"}
	if maxHeight > 0 {
		// Только даунскейл (min): экран ≥ видео → размеры не меняются,
		// апскейла не бывает. Высота принудительно чётная (yuv420p падает
		// на нечётной, а min(ih,…) может вернуть исходную нечётную);
		// ширина -2 — по аспекту и тоже чётная.
		args = append(args, "-vf", fmt.Sprintf("scale=-2:2*trunc(min(ih\\,%d)/2)", maxHeight))
	}
	switch encoder {
	// NVENC чуть щедрее по CQ-качеству: аппаратный кодер при равном
	// качестве даёт файл больше — компенсируем целевым качеством.
	case "hevc_nvenc":
		args = append(args, "-c:v", "hevc_nvenc", "-preset", "p5", "-tune", "hq",
			"-rc", "vbr", "-cq", "27", "-b:v", "0", "-pix_fmt", "yuv420p")
	case "h264_nvenc":
		args = append(args, "-c:v", "h264_nvenc", "-preset", "p5", "-tune", "hq",
			"-rc", "vbr", "-cq", "24", "-b:v", "0", "-spatial-aq", "1", "-pix_fmt", "yuv420p")
	// CPU-кодеки жёстко ограничены половиной ядер: без лимита libx265 на
	// малом хосте съедает все ядра на часы, Go-сервер не успевает даже
	// принять TCP-соединение и Caddy отвечает клиентам 502.
	case "libx265":
		t := cpuEncodeThreads()
		args = append(args, "-c:v", "libx265", "-preset", "fast", "-crf", "24", "-pix_fmt", "yuv420p",
			"-threads", strconv.Itoa(t), "-x265-params", fmt.Sprintf("pools=%d", t))
	default:
		args = append(args, "-c:v", "libx264", "-preset", "fast", "-crf", "22",
			"-profile:v", "high", "-pix_fmt", "yuv420p", "-threads", strconv.Itoa(cpuEncodeThreads()))
	}
	for n, idx := range selectOfflineAudio(probe, langs) {
		args = append(args, "-map", fmt.Sprintf("0:%d", idx),
			fmt.Sprintf("-c:a:%d", n), "aac",
			fmt.Sprintf("-ac:a:%d", n), "2",
			fmt.Sprintf("-b:a:%d", n), "192k")
		disp := "0"
		if n == 0 {
			disp = "default"
		}
		args = append(args, fmt.Sprintf("-disposition:a:%d", n), disp)
	}
	// Все субтитры (включая графические — MKV их умеет), шрифты и главы.
	args = append(args,
		"-map", "0:s?", "-c:s", "copy",
		"-map", "0:t?", "-c:t", "copy",
		"-map_chapters", "0",
		"-f", "matroska", "-progress", "pipe:1", "-nostats", dst)
	return args
}
