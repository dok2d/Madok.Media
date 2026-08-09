package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	chixmw "github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/dok/madok-media/internal/admin"
	"github.com/dok/madok-media/internal/apk"
	"github.com/dok/madok-media/internal/auth"
	"github.com/dok/madok-media/internal/catalog"
	"github.com/dok/madok-media/internal/config"
	"github.com/dok/madok-media/internal/convert"
	"github.com/dok/madok-media/internal/db"
	"github.com/dok/madok-media/internal/handler"
	"github.com/dok/madok-media/internal/history"
	"github.com/dok/madok-media/internal/jobs"
	"github.com/dok/madok-media/internal/lastfm"
	"github.com/dok/madok-media/internal/logging"
	"github.com/dok/madok-media/internal/metadata"
	"github.com/dok/madok-media/internal/metrics"
	ratemw "github.com/dok/madok-media/internal/middleware"
	"github.com/dok/madok-media/internal/openapi"
	"github.com/dok/madok-media/internal/playlists"
	"github.com/dok/madok-media/internal/scanner"
	"github.com/dok/madok-media/internal/streaming"
	"github.com/dok/madok-media/internal/webui"
	"github.com/go-chi/chi/v5"
)

func main() {
	cfg := config.Load()

	log := logging.New(cfg.LogLevel, cfg.LogFormat)

	// Security-critical config invariants (empty HMAC secret → forgeable tokens).
	if warn, err := cfg.Validate(); err != nil {
		log.Error("invalid configuration", "error", err)
		os.Exit(1)
	} else if warn != "" {
		log.Warn("configuration warning", "warning", warn)
	}
	if cfg.MetricsToken == "" {
		log.Warn("/metrics is served without a token (set METRICS_TOKEN to protect it)")
	}

	ctx := context.Background()

	appDB, err := db.New(ctx, cfg.DatabaseURL, log)
	if err != nil {
		log.Error("failed to initialize database", "error", err)
		os.Exit(1)
	}
	defer appDB.Close()

	// ── Stores & rate limiter (stage 02) ───────────────────────────
	sessionStore := auth.NewSessionStore(appDB.Pool(), log, cfg.SessionTTL)
	userStore := auth.NewUserStore(appDB.Pool(), log)
	inviteStore := auth.NewInviteStore(appDB.Pool(), log, auth.InviteDefaultTTL)
	settingsStore := auth.NewSettingsStore(appDB.Pool(), log)

	authRateLimiter := ratemw.NewRateLimiter(log, cfg.AuthRateLimit, cfg.AuthRateBurst, cfg.APIRateLimit, cfg.AccountLockMax, cfg.AccountLockDuration)

	authHandler := auth.NewHandler(userStore, sessionStore, inviteStore, settingsStore, authRateLimiter, log, cfg)

	// Bootstrap admin CLI command: ./server bootstrap-admin --username=admin
	if len(os.Args) >= 3 && os.Args[1] == "bootstrap-admin" {
		username := ""
		for i := 2; i < len(os.Args); i++ {
			arg := os.Args[i]
			if strings.HasPrefix(arg, "--username=") {
				username = arg[len("--username="):]
			} else if !strings.HasPrefix(arg, "-") && !strings.HasPrefix(arg, "/") {
				username = arg
			}
		}

		result, err := authHandler.BootstrapAdmin(username)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}

		if result.Created {
			fmt.Printf("First admin created:\n  username: %s\n  password: %s\n  role:     %s\n",
				result.Username, result.Password, result.Role)
		} else {
			fmt.Printf("%s\n", result.Message)
		}
		os.Exit(0)
	}

	// Optional auto-bootstrap on first start via env vars (no admin yet).
	if os.Getenv("BOOTSTRAP_ADMIN_USERNAME") != "" && os.Getenv("BOOTSTRAP_ADMIN_PASSWORD") != "" {
		if result, err := authHandler.BootstrapAdmin(""); err != nil {
			log.Error("auto bootstrap admin failed", "error", err)
		} else if result.Created {
			log.Info("auto bootstrap admin created", "username", result.Username)
		}
	}

	// ── Router & global middleware ─────────────────────────────────
	router := chi.NewRouter()
	router.Use(chixmw.RequestID)
	// HEAD → GET: ТВ и DLNA-рендереры проверяют медиа-URL HEAD-запросом до
	// скачивания; без этого chi отвечал 405 и ТВ считал формат неподдерживаемым.
	router.Use(chixmw.GetHead)
	// Trust X-Forwarded-For only from configured proxies (not chi's RealIP, which
	// trusts it unconditionally and lets clients spoof their IP past rate limits).
	router.Use(ratemw.TrustedRealIP(cfg.TLSTrustedProxies))
	router.Use(logging.Middleware(log))
	router.Use(chixmw.Recoverer)
	router.Use(ratemw.SecurityHeaders)
	// 16 MB ceiling: covers/avatars (≤2 MB) and JSON stay well under; media
	// downloads are GET (exempt). Stops memory-spiking oversized request bodies.
	router.Use(ratemw.MaxBodyBytes(16<<20, "/api/v1/admin/backups"))
	router.Use(chixmw.Timeout(60 * time.Second))
	// Сжатие текстовых ответов: JS-бандл (~1.9МБ) и большие JSON ужимаются
	// в 3-4 раза — первая отрисовка заметно быстрее. Аудио/видео/картинки
	// не подпадают (типы не в списке), стриминг не затронут.
	router.Use(chixmw.Compress(5,
		"text/html", "text/css", "text/plain", "text/javascript",
		"application/javascript", "application/json", "image/svg+xml",
		"application/manifest+json"))
	router.Use(metrics.Middleware)
	router.Use(ratemw.APIRateLimit(authRateLimiter))
	router.Use(ratemw.CORS(cfg.CORSAllowedOrigins))
	router.Use(ratemw.CSRFProtect(cfg.CORSAllowedOrigins))

	rh := handler.NewHealthHandler(appDB.Pool(), log)
	router.Get("/healthz", rh.Healthz)
	router.Get("/readyz", rh.Readyz)
	router.Get("/startup", rh.Readyz) // ready once DB is reachable + migrated
	router.Handle("/metrics", metrics.Handler(cfg.MetricsToken))

	// OpenAPI spec + Swagger UI (SPEC §3).
	openapi.Routes(router)

	// Auth, users, invites, admin (stage 02).
	authHandler.Routes(router)

	// Background context for long-running workers; cancelled on shutdown.
	cleanupCtx, stopCleanup := context.WithCancel(context.Background())
	defer stopCleanup()

	// Catalog read API + search (stage 05) — all endpoints require a session.
	catalogStore := catalog.NewStore(appDB.Pool(), log)
	router.Group(func(cr chi.Router) {
		cr.Use(authHandler.RequireAuth)
		catalogStore.Routes(cr)
	})
	// Admin-only catalog editing/deletion (metadata overrides, soft/hard delete).
	router.Group(func(cr chi.Router) {
		cr.Use(authHandler.RequireAuth)
		cr.Use(authHandler.RequireAdmin)
		catalogStore.AdminRoutes(cr)
	})

	// Конвертер видео (админ): подготовка сырых файлов в целевой формат
	// проекта (H.264+AAC MP4) — очередь заданий + фоновый воркер.
	convStore := convert.NewStore(appDB.Pool(), log, []string{cfg.MediaAudioRoot, cfg.MediaVideoRoot})
	router.Group(func(cr chi.Router) {
		cr.Use(authHandler.RequireAuth)
		cr.Use(authHandler.RequireAdmin)
		convStore.Routes(cr)
	})
	// Оффлайн-конвертация для мобильного клиента (скачивание в кэш телефона)
	// — пользовательские маршруты, без прав администратора.
	router.Group(func(cr chi.Router) {
		cr.Use(authHandler.RequireAuth)
		convStore.UserRoutes(cr)
	})
	convStore.Start(cleanupCtx)

	// Streaming (stage 06) — token/session-protected media delivery.
	streamStore := streaming.NewStore(appDB.Pool(), log, authHandler, cfg.SessionCookieSecret,
		cfg.HLSDir, cfg.ThumbnailsDir, cfg.HLSIdleTimeout)
	streamStore.Routes(router)
	streamStore.StartGC(cleanupCtx)

	// Covers (stage 04) — public, cacheable image endpoint.
	coverStore, err := metadata.NewCoverStore(cfg.CoversDir)
	if err != nil {
		log.Warn("cover store init failed; covers disabled", "error", err)
	} else {
		coverStore.Routes(router)
		catalogStore.SetCovers(coverStore) // enable admin series cover uploads
		// Similar artists: Deezer related-artists cache, refreshed lazily when an
		// artist page is opened (keyless API, same pacing as portraits).
		catalogStore.SetSimilarFetcher(metadata.NewArtistSimilar(appDB.Pool(), log))
	}

	// Playlists (stage 11) — require a session.
	playlistStore := playlists.NewStore(appDB.Pool(), log, coverStore)
	router.Group(func(pr chi.Router) {
		pr.Use(authHandler.RequireAuth)
		playlistStore.Routes(pr)
	})

	// History + resume (stage 13) — require a session.
	historyStore := history.NewStore(appDB.Pool(), log)
	router.Group(func(hr chi.Router) {
		hr.Use(authHandler.RequireAuth)
		historyStore.Routes(hr)
	})
	// Auto-create monthly listening_events partitions.
	go db.RunPartitionMaintenance(cleanupCtx, appDB.Pool(), log)

	// Last.fm scrobbling (stage 14) — hooks into history; offline retry worker.
	lastfmSvc := lastfm.NewService(appDB.Pool(), log, lastfm.NewClient(cfg.LastfmAPIKey, cfg.LastfmAPISecret), cfg.SessionCookieSecret)
	historyStore.SetScrobbler(lastfmSvc)
	router.Group(func(lr chi.Router) {
		lr.Use(authHandler.RequireAuth)
		lastfmSvc.Routes(lr)
	})
	if lastfmSvc.Enabled() {
		go lastfmSvc.RunWorker(cleanupCtx)
	}

	// Admin panel endpoints (stage 15) — require admin role.
	adminStore := admin.NewStore(appDB.Pool(), log, cfg.TagBackupDir, cfg.DBBackupDir, cfg.DatabaseURL, cfg.CoversDir,
		[]admin.DiskPath{
			{Label: "Бэкапы", Path: cfg.DBBackupDir},
			{Label: "Обложки", Path: cfg.CoversDir},
			{Label: "Аудио", Path: cfg.MediaAudioRoot},
			{Label: "Видео", Path: cfg.MediaVideoRoot},
		})
	router.Group(func(ar chi.Router) {
		ar.Use(authHandler.RequireAuth)
		ar.Use(authHandler.RequireAdmin)
		adminStore.Routes(ar)
	})

	// Android-приложение: HEAD — проверка наличия (кнопка на сайте),
	// GET — скачивание. Без аутентификации: APK нужен и до логина.
	serveAPK := func(w http.ResponseWriter, r *http.Request) {
		if cfg.AndroidAPKPath == "" {
			http.NotFound(w, r)
			return
		}
		if info, err := os.Stat(cfg.AndroidAPKPath); err != nil || info.IsDir() || info.Size() == 0 {
			// отсутствует или это пустой каталог, созданный маунтом
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/vnd.android.package-archive")
		w.Header().Set("Content-Disposition", `attachment; filename="madok-media.apk"`)
		http.ServeFile(w, r, cfg.AndroidAPKPath)
	}
	router.Get("/app/madok-media.apk", serveAPK)
	router.Head("/app/madok-media.apk", serveAPK)

	// Версия выложенного APK — для кнопки «Обновить» в мобильном клиенте.
	// Манифест парсится один раз на mtime файла.
	var apkVerMu sync.Mutex
	var apkVerMtime time.Time
	var apkVerCached *apk.Info
	router.Get("/app/version", func(w http.ResponseWriter, r *http.Request) {
		if cfg.AndroidAPKPath == "" {
			http.NotFound(w, r)
			return
		}
		info, err := os.Stat(cfg.AndroidAPKPath)
		if err != nil || info.IsDir() || info.Size() == 0 {
			http.NotFound(w, r)
			return
		}
		apkVerMu.Lock()
		defer apkVerMu.Unlock()
		if apkVerCached == nil || !info.ModTime().Equal(apkVerMtime) {
			parsed, err := apk.ParseInfo(cfg.AndroidAPKPath)
			if err != nil {
				log.Warn("apk version parse failed", "error", err)
				http.NotFound(w, r)
				return
			}
			apkVerCached = parsed
			apkVerMtime = info.ModTime()
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"version_code": apkVerCached.VersionCode,
			"version_name": apkVerCached.VersionName,
			"size_bytes":   info.Size(),
		})
	})

	// Frontend SPA (stage 07) — serves built assets with index.html fallback.
	router.NotFound(webui.Handler(cfg.WebDir))

	// Background metadata enrichment + BPM analysis (stage 04). The BPM analyzer
	// is created unconditionally so the admin "recalculate BPM" action works even
	// with the periodic metadata loop disabled.
	bpmAnalyzer := metadata.NewBPMAnalyzer(appDB.Pool(), log, cfg.AubioTrackBin, cfg.BPMWorkers)
	// ReplayGain через ffmpeg ebur128 — не зависит от опциональных анализаторов:
	// без него библиотека без RG-тегов при ANALYZERS=none не выравнивается вовсе.
	rgainAnalyzer := metadata.NewRGainAnalyzer(appDB.Pool(), log, cfg.BPMWorkers)
	// Essentia descriptor analyzer — optional (no-ops if the extractor binary is
	// absent), created unconditionally so the admin trigger works regardless.
	essentiaAnalyzer := metadata.NewEssentiaAnalyzer(appDB.Pool(), log, cfg.EssentiaBin, cfg.EssentiaWorkers)
	// ML embeddings (MusiCNN) — optional external analyzer, same pattern.
	mlAnalyzer := metadata.NewMLAnalyzer(appDB.Pool(), log, cfg.MLBin, cfg.MLWorkers)
	var artistImages *metadata.ArtistImages
	var containerCovers *metadata.ContainerCovers
	if coverStore != nil {
		artistImages = metadata.NewArtistImages(appDB.Pool(), log, coverStore)
		containerCovers = metadata.NewContainerCovers(appDB.Pool(), log, coverStore)
	}

	// Admin job queue: serialized maintenance work (scan / metadata refresh per
	// directory, BPM, artist images) with per-job cancellation.
	jobQueue := jobs.NewQueue(log)
	jobQueue.Register(jobs.KindBPM, func(ctx context.Context, j *jobs.Job) error {
		// ErrBusy propagates as-is: the queue's busy-retry matches its text and
		// waits for the concurrent pass instead of reporting instant success.
		n, err := bpmAnalyzer.RunOnce(ctx, j.Path)
		if err != nil {
			return err
		}
		j.Note = fmt.Sprintf("проанализировано треков: %d", n)
		return nil
	})
	jobQueue.Register(jobs.KindEssentia, func(ctx context.Context, j *jobs.Job) error {
		n, err := essentiaAnalyzer.RunOnce(ctx, j.Path)
		if err != nil {
			return err
		}
		j.Note = fmt.Sprintf("дескрипторов посчитано: %d", n)
		return nil
	})
	jobQueue.Register(jobs.KindML, func(ctx context.Context, j *jobs.Job) error {
		n, err := mlAnalyzer.RunOnce(ctx, j.Path)
		if err != nil {
			return err
		}
		j.Note = fmt.Sprintf("эмбеддингов посчитано: %d", n)
		return nil
	})
	jobQueue.Register(jobs.KindDedupe, func(ctx context.Context, j *jobs.Job) error {
		cleaned, removed, _, err := catalogStore.CleanupDuplicates(ctx, nil)
		if err != nil {
			return err
		}
		vCleaned, vRemoved, _, err := catalogStore.CleanupVideoDuplicates(ctx, nil)
		if err != nil {
			return err
		}
		j.Note = fmt.Sprintf("аудио: групп %d, скрыто %d · видео: групп %d, скрыто %d",
			cleaned, removed, vCleaned, vRemoved)
		return nil
	})
	jobQueue.Register(jobs.KindCleanup, func(ctx context.Context, j *jobs.Job) error {
		counts, err := catalogStore.CleanupCatalog(ctx)
		if err != nil {
			return err
		}
		j.Note = fmt.Sprintf("слито: исп. %d, альб. %d, жанр. %d · удалено пустых: альб. %d, исп. %d, жанр. %d",
			counts["merged_artists"], counts["merged_albums"], counts["merged_genres"],
			counts["deleted_albums"], counts["deleted_artists"], counts["deleted_genres"])
		return nil
	})
	if artistImages != nil {
		jobQueue.Register(jobs.KindArtistImages, func(ctx context.Context, _ *jobs.Job) error {
			return artistImages.RunOnce(ctx)
		})
	}
	if containerCovers != nil {
		jobQueue.Register(jobs.KindSeriesCovers, func(ctx context.Context, j *jobs.Job) error {
			n, err := containerCovers.RunOnce(ctx)
			if err != nil {
				return err
			}
			j.Note = fmt.Sprintf("получено постеров: %d", n)
			return nil
		})
	}
	jobQueue.Start(cleanupCtx)
	if cfg.MetadataEnabled && coverStore != nil {
		enricher := metadata.NewEnricher(appDB.Pool(), log, coverStore, cfg.TMDBAPIKey, cfg.TagBackupDir)
		jobQueue.Register(jobs.KindEnrich, func(ctx context.Context, _ *jobs.Job) error {
			return enricher.RunOnce(ctx)
		})
		go runMetadataLoop(cleanupCtx, log, cfg.MetadataInterval, bpmAnalyzer, rgainAnalyzer, essentiaAnalyzer, mlAnalyzer, enricher, artistImages, containerCovers)
	}
	// Admin: on-demand BPM recalculation (fills tracks with NULL bpm) + progress,
	// without needing a rescan.
	router.Group(func(r chi.Router) {
		r.Use(authHandler.RequireAuth)
		r.Use(authHandler.RequireAdmin)
		r.Post("/api/v1/admin/bpm/analyze", func(w http.ResponseWriter, req *http.Request) {
			started := bpmAnalyzer.Trigger(cleanupCtx)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]bool{"started": started})
		})
		// Admin: on-demand Essentia descriptor analysis (danceability/key/loudness)
		// + progress. No-ops (started=false) if the extractor binary is absent.
		r.Post("/api/v1/admin/essentia/analyze", func(w http.ResponseWriter, req *http.Request) {
			started := essentiaAnalyzer.Trigger(cleanupCtx)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]bool{"started": started})
		})
		r.Get("/api/v1/admin/essentia/status", func(w http.ResponseWriter, req *http.Request) {
			running, done, total, available := essentiaAnalyzer.Status()
			pending := countQuery(req.Context(), appDB.Pool(), `SELECT count(*) FROM tracks WHERE descriptors_analyzed_at IS NULL AND deleted_at IS NULL AND section_id IS NULL`)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"running": running, "done": done, "total": total, "available": available, "pending": pending,
			})
		})
		// Admin: ML embeddings (MusiCNN) — trigger + progress.
		r.Post("/api/v1/admin/ml/analyze", func(w http.ResponseWriter, req *http.Request) {
			started := mlAnalyzer.Trigger(cleanupCtx)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]bool{"started": started})
		})
		r.Get("/api/v1/admin/ml/status", func(w http.ResponseWriter, req *http.Request) {
			running, done, total, available := mlAnalyzer.Status()
			pending := countQuery(req.Context(), appDB.Pool(), `SELECT count(*) FROM tracks WHERE ml_analyzed_at IS NULL AND deleted_at IS NULL AND section_id IS NULL`)
			embedded := countQuery(req.Context(), appDB.Pool(), `SELECT count(*) FROM track_embeddings`)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"running": running, "done": done, "total": total, "available": available,
				"pending": pending, "embedded": embedded,
			})
		})
		// Admin job queue: enqueue / list / cancel maintenance jobs.
		r.Post("/api/v1/admin/jobs", func(w http.ResponseWriter, req *http.Request) {
			var body struct {
				Kind  string   `json:"kind"`
				Path  string   `json:"path"`
				Kinds []string `json:"kinds"`
			}
			if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
				http.Error(w, `{"error":{"code":"bad_request","message":"invalid json"}}`, http.StatusBadRequest)
				return
			}
			j, err := jobQueue.Enqueue(jobs.Kind(body.Kind), body.Path, body.Kinds)
			if err != nil {
				http.Error(w, `{"error":{"code":"bad_request","message":"`+err.Error()+`"}}`, http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(j)
		})
		r.Get("/api/v1/admin/jobs", func(w http.ResponseWriter, req *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(jobQueue.Snapshot())
		})
		r.Delete("/api/v1/admin/jobs/{id}", func(w http.ResponseWriter, req *http.Request) {
			ok := jobQueue.Cancel(chi.URLParam(req, "id"))
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]bool{"cancelled": ok})
		})

		// Admin: on-demand artist-image fetch pass (Deezer → cover cache).
		r.Post("/api/v1/admin/artist-images/run", func(w http.ResponseWriter, req *http.Request) {
			started := artistImages != nil
			if started {
				go func() {
					if err := artistImages.RunOnce(cleanupCtx); err != nil {
						log.Warn("artist images run failed", "error", err)
					}
				}()
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]bool{"started": started})
		})
		r.Get("/api/v1/admin/artist-images/status", func(w http.ResponseWriter, req *http.Request) {
			pending := countQuery(req.Context(), appDB.Pool(), `SELECT count(*) FROM artists WHERE has_image = false AND name <> '(Unknown Artist)'`)
			done := countQuery(req.Context(), appDB.Pool(), `SELECT count(*) FROM artists WHERE has_image = true`)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"pending": pending, "done": done})
		})
		r.Get("/api/v1/admin/bpm/status", func(w http.ResponseWriter, req *http.Request) {
			running, done, total, available := bpmAnalyzer.Status()
			pending := countQuery(req.Context(), appDB.Pool(), `SELECT count(*) FROM tracks WHERE bpm IS NULL AND deleted_at IS NULL AND section_id IS NULL`)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"running": running, "done": done, "total": total, "available": available, "pending": pending,
			})
		})
	})

	// Background cleanup of expired sessions (task §10).
	go func() {
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-cleanupCtx.Done():
				return
			case <-ticker.C:
				if _, err := sessionStore.CleanupExpired(cleanupCtx); err != nil {
					log.Warn("session cleanup failed", "error", err)
				}
			}
		}
	}()

	// ── Scanner engine (stage 03) ────────────────────────────────
	scanCfg := scanner.Config{
		AudioRoot: cfg.MediaAudioRoot,
		VideoRoot: cfg.MediaVideoRoot,
		Workers:   cfg.ScanWorkers,
		Interval:  cfg.ScanInterval,
	}

	engine, err := scanner.NewEngine(scanCfg, appDB.Pool(), log)
	if err != nil {
		log.Warn("scanner engine init failed", "error", err)
	} else {
		if coverStore != nil {
			engine.SetCoverSink(coverStore) // extract embedded album art on scan
		}
		catalogStore.SetReindexer(engine) // dir→section changes re-parse in place
		// Scan / metadata-refresh jobs: a full (non-incremental) pass re-probes
		// every file and rewrites its row in place, so "refresh metadata" for a
		// directory is a full scan scoped to that path.
		scanRunner := func(ctx context.Context, j *jobs.Job) error {
			if j.Path != "" && !engine.UnderAnyRoot(j.Path) {
				return fmt.Errorf("path is outside the media roots")
			}
			return engine.RunScan(ctx, scanner.ScanOpts{Incremental: false, Kinds: j.Kinds, Path: j.Path})
		}
		jobQueue.Register(jobs.KindScan, scanRunner)
		jobQueue.Register(jobs.KindRefreshMeta, scanRunner)
		scannerHandler := scanner.NewHandler(engine, log)
		router.Group(func(r chi.Router) {
			r.Use(authHandler.RequireAuth)
			r.Use(authHandler.RequireAdmin)
			r.Get("/api/v1/admin/scan/status", scannerHandler.Status)
			r.Get("/api/v1/admin/scan/browse", scannerHandler.Browse)
			r.Get("/api/v1/admin/scan/count", scannerHandler.Count)
			r.Get("/api/v1/admin/scan/dirinfo", scannerHandler.DirInfo)
			r.Get("/api/v1/admin/scan/items", scannerHandler.Items)
			r.Post("/api/v1/admin/scan/purge", scannerHandler.Purge)
			r.Post("/api/v1/admin/scan/start", scannerHandler.Start)
			r.Post("/api/v1/admin/scan/stop", scannerHandler.Stop)
		})
		engine.Start(ctx)
		log.Info("media scanner started", "interval", cfg.ScanInterval.String())

		// Optional inotify watcher for near-real-time updates (SPEC §4 task 11).
		// Falls back silently to periodic scanning if it can't start.
		if cfg.InotifyEnabled {
			if err := engine.StartWatcher(ctx); err != nil {
				log.Warn("inotify watcher failed to start; relying on periodic scan", "error", err)
			}
		}
	}

	// Prometheus gauge collector (stage 16).
	go metrics.StartCollector(cleanupCtx, metrics.Sources{
		PoolStat: func() (int32, int32, int32) {
			st := appDB.Pool().Stat()
			return st.AcquiredConns(), st.IdleConns(), st.TotalConns()
		},
		ScanStatus: func() float32 {
			if engine != nil {
				return engine.Status().ProgressPercent
			}
			return 0
		},
		FailedFiles: func(c context.Context) int64 {
			return countQuery(c, appDB.Pool(), `SELECT count(*) FROM failed_files WHERE ignored=false`)
		},
		LastfmQueue: func(c context.Context) int64 {
			return countQuery(c, appDB.Pool(), `SELECT count(*) FROM lastfm_pending_scrobbles WHERE failed=false`)
		},
		BPMPending: func(c context.Context) int64 {
			return countQuery(c, appDB.Pool(), `SELECT count(*) FROM tracks WHERE bpm IS NULL AND deleted_at IS NULL AND section_id IS NULL`)
		},
		HLSSessions: streamStore.HLSSessionCount,
	})

	addr := cfg.ListenAddr
	if addr == "" {
		addr = ":8080"
	}

	srv := &http.Server{
		Addr:    addr,
		Handler: router,
		// Streaming responses can be long-lived, so no WriteTimeout; header read
		// and idle keep-alive still get bounds (slowloris protection).
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	go func() {
		log.Info("starting http server", "addr", addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("server error", "error", err)
			os.Exit(1)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGTERM, syscall.SIGINT)
	sig := <-quit

	log.Info("shutting down server", "signal", sig)

	ctx2, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()

	// Stop the media scanner before shutting down HTTP.
	if engine != nil {
		engine.Stop()
		log.Info("scanner stopped")
	}
	// Terminate active HLS ffmpeg sessions.
	streamStore.Shutdown()

	// Stop background workers (metrics, lastfm, partitions, cleanup, metadata).
	stopCleanup()

	if err := srv.Shutdown(ctx2); err != nil {
		log.Error("graceful shutdown failed", "error", err)
		os.Exit(1)
	}

	log.Info("server stopped")
}

// countQuery runs a scalar count query, returning 0 on error (metrics best-effort).
func countQuery(ctx context.Context, pool *pgxpool.Pool, q string) int64 {
	var n int64
	if err := pool.QueryRow(ctx, q).Scan(&n); err != nil {
		return 0
	}
	return n
}

// runMetadataLoop runs BPM analysis and external enrichment shortly after start
// and then on a fixed interval, until the context is cancelled.
func runMetadataLoop(ctx context.Context, log *slog.Logger, interval time.Duration, bpm *metadata.BPMAnalyzer, rgain *metadata.RGainAnalyzer, essentia *metadata.EssentiaAnalyzer, ml *metadata.MLAnalyzer, enricher *metadata.Enricher, artistImages *metadata.ArtistImages, containerCovers *metadata.ContainerCovers) {
	if interval <= 0 {
		interval = 6 * time.Hour
	}
	run := func() {
		// ReplayGain — ПЕРВЫМ: без него плейлисты скачут по громкости, а полный
		// Essentia-проход (который тоже заполняет replay_gain) занимает недели.
		if _, err := rgain.RunOnce(ctx); err != nil && !errors.Is(err, metadata.ErrRGainBusy) {
			log.Warn("replaygain analysis run failed", "error", err)
		}
		if _, err := bpm.RunOnce(ctx); err != nil && !errors.Is(err, metadata.ErrBusy) {
			log.Warn("bpm analysis run failed", "error", err)
		}
		// Essentia и ML — ПАРАЛЛЕЛЬНО: на большой библиотеке полный проход
		// дескрипторов занимает недели, и последовательный порядок означал бы,
		// что ML-эмбеддинги не начнутся вовсе. Анализаторы независимы (свои
		// guard'ы), у каждого свой пул воркеров.
		var wgA sync.WaitGroup
		wgA.Add(2)
		go func() {
			defer wgA.Done()
			if _, err := essentia.RunOnce(ctx); err != nil && !errors.Is(err, metadata.ErrEssentiaBusy) {
				log.Warn("essentia analysis run failed", "error", err)
			}
		}()
		go func() {
			defer wgA.Done()
			if _, err := ml.RunOnce(ctx); err != nil && !errors.Is(err, metadata.ErrMLBusy) {
				log.Warn("ml analysis run failed", "error", err)
			}
		}()
		wgA.Wait()
		if err := enricher.RunOnce(ctx); err != nil {
			log.Warn("enrichment run failed", "error", err)
		}
		if artistImages != nil {
			if err := artistImages.RunOnce(ctx); err != nil {
				log.Warn("artist images run failed", "error", err)
			}
		}
		if containerCovers != nil {
			if _, err := containerCovers.RunOnce(ctx); err != nil {
				log.Warn("container covers run failed", "error", err)
			}
		}
	}

	// Initial pass after a short delay so the first scan can populate the catalog.
	select {
	case <-ctx.Done():
		return
	case <-time.After(30 * time.Second):
		run()
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			run()
		}
	}
}
