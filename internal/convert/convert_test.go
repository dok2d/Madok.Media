package convert

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Апостроф внутри одиночных кавычек ffmpeg не экранирует: «Ocean's Eleven»
// раньше превращался в «Ocean\s Eleven» и вшивание субтитров падало.
func TestEscapeFilterPath(t *testing.T) {
	got := escapeFilterPath(`/m/Ocean's 11: [a],b\c.mkv`)
	want := `/m/Ocean'\\\''s 11\: \[a\]\,b\\c.mkv`
	if got != want {
		t.Fatalf("escapeFilterPath = %s, want %s", got, want)
	}
}

// makeSource собирает MKV «как из торрента»: h264-видео, дорожка ac3 (rus,
// непроигрываемая браузером) + aac (eng), текстовые субтитры.
func makeSource(t *testing.T, dir string) string {
	t.Helper()
	srt := filepath.Join(dir, "s.srt")
	if err := os.WriteFile(srt, []byte("1\n00:00:00,000 --> 00:00:01,500\nПривет\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(dir, "src.mkv")
	cmd := exec.Command("ffmpeg", "-y",
		"-f", "lavfi", "-i", "testsrc2=s=320x180:d=2",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=2",
		"-f", "lavfi", "-i", "sine=frequency=880:duration=2",
		"-i", srt,
		"-map", "0:v", "-map", "1:a", "-map", "2:a", "-map", "3:s",
		"-c:v", "libx264", "-preset", "ultrafast",
		"-c:a:0", "ac3", "-c:a:1", "aac", "-c:s", "srt",
		"-metadata:s:a:0", "language=rus", "-metadata:s:a:1", "language=eng",
		src)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("make source: %v\n%s", err, out)
	}
	return src
}

func findStream(streams []StreamInfo, typ string, nth int) *StreamInfo {
	n := 0
	for i := range streams {
		if streams[i].Type == typ {
			if n == nth {
				return &streams[i]
			}
			n++
		}
	}
	return nil
}

// Полный конвейер: probe → BuildArgs → ffmpeg → probe результата. Проверяет
// целевой формат, автопринуждение default-дорожки к AAC (ac3 в raw-режиме
// нем), copy второй дорожки и перенос субтитров в mov_text.
func TestConvertPipeline(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	dir := t.TempDir()
	src := makeSource(t, dir)
	ctx := context.Background()

	probe, err := ProbeFile(ctx, src)
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	a0 := findStream(probe.Streams, "audio", 0)
	a1 := findStream(probe.Streams, "audio", 1)
	sub := findStream(probe.Streams, "subtitle", 0)
	if a0 == nil || a1 == nil || sub == nil {
		t.Fatalf("source streams missing: %+v", probe.Streams)
	}
	if a0.Codec != "ac3" || a0.Lang != "rus" || !sub.TextSub {
		t.Fatalf("unexpected source: a0=%+v sub=%+v", a0, sub)
	}

	dst := filepath.Join(dir, "out.mp4")
	opts := Options{
		Encoder: "libx264",
		CRF:     23,
		Audio: []AudioSel{
			{Index: a0.Index, Mode: "copy", Default: true}, // ac3 → должен принудиться в aac
			{Index: a1.Index, Mode: "copy"},                // aac copy
		},
		Subs: []int{sub.Index},
	}
	args := BuildArgs(src, dst, opts, probe)
	if out, err := exec.Command("ffmpeg", args...).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg %v: %v\n%s", args, err, out)
	}

	got, err := ProbeFile(ctx, dst)
	if err != nil {
		t.Fatalf("probe out: %v", err)
	}
	v := findStream(got.Streams, "video", 0)
	if v == nil || v.Codec != "h264" || v.PixFmt != "yuv420p" {
		t.Errorf("video = %+v, want h264 yuv420p", v)
	}
	o0 := findStream(got.Streams, "audio", 0)
	o1 := findStream(got.Streams, "audio", 1)
	if o0 == nil || o0.Codec != "aac" || !o0.Default {
		t.Errorf("audio0 = %+v, want aac default (ac3 must be transcoded)", o0)
	}
	if o1 == nil || o1.Codec != "aac" || o1.Default {
		t.Errorf("audio1 = %+v, want aac copy, non-default", o1)
	}
	os := findStream(got.Streams, "subtitle", 0)
	if os == nil || os.Codec != "mov_text" {
		t.Errorf("subtitle = %+v, want mov_text", os)
	}
	if got.DurationSeconds < 1.8 || got.DurationSeconds > 2.3 {
		t.Errorf("duration %.2f, want ~2s", got.DurationSeconds)
	}
}

// Вшивание субтитров: кадр с сабами должен отличаться от кадра без них —
// сравниваем размеры выходов не будем (шатко), просто проверяем, что ffmpeg
// принимает наши аргументы с фильтром subtitles и виде-поток кодируется.
func TestConvertBurnSubs(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	dir := t.TempDir()
	src := makeSource(t, dir)
	probe, err := ProbeFile(context.Background(), src)
	if err != nil {
		t.Fatal(err)
	}
	sub := findStream(probe.Streams, "subtitle", 0)
	a0 := findStream(probe.Streams, "audio", 0)
	dst := filepath.Join(dir, "burn.mp4")
	opts := Options{
		Encoder:      "libx264",
		CRF:          28,
		Audio:        []AudioSel{{Index: a0.Index, Mode: "aac", Default: true}},
		BurnSubIndex: &sub.Index,
	}
	args := BuildArgs(src, dst, opts, probe)
	if out, err := exec.Command("ffmpeg", args...).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg burn: %v\n%s", err, out)
	}
	got, err := ProbeFile(context.Background(), dst)
	if err != nil || findStream(got.Streams, "video", 0) == nil {
		t.Fatalf("burned output invalid: %v", err)
	}
}

// Аудиофайлы: конвейер BuildAudioArgs (wav → flac) и авто-выбор дорожек.
func TestAudioPipelineAndDeriveAuto(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	dir := t.TempDir()
	wav := filepath.Join(dir, "in.wav")
	if out, err := exec.Command("ffmpeg", "-y", "-f", "lavfi", "-i",
		"sine=frequency=440:duration=1", wav).CombinedOutput(); err != nil {
		t.Fatalf("make wav: %v\n%s", err, out)
	}
	probe, err := ProbeFile(context.Background(), wav)
	if err != nil {
		t.Fatal(err)
	}
	if HasVideo(probe) {
		t.Fatal("wav must not be video")
	}
	dst := filepath.Join(dir, "out.flac")
	args := BuildAudioArgs(wav, dst, "flac", probe)
	if out, err := exec.Command("ffmpeg", args...).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v\n%s", err, out)
	}
	got, err := ProbeFile(context.Background(), dst)
	if err != nil || findStream(got.Streams, "audio", 0) == nil ||
		findStream(got.Streams, "audio", 0).Codec != "flac" {
		t.Fatalf("flac output invalid: %v %+v", err, got)
	}

	// DeriveAuto на видеоисточнике: приоритет eng → английская дорожка
	// первая и default, все текстовые сабы взяты.
	src := makeSource(t, dir)
	vprobe, err := ProbeFile(context.Background(), src)
	if err != nil {
		t.Fatal(err)
	}
	audio, subs := DeriveAuto(vprobe, []string{"eng", "rus"})
	if len(audio) != 2 || len(subs) != 1 {
		t.Fatalf("derive: audio=%d subs=%d", len(audio), len(subs))
	}
	byIdx := map[int]StreamInfo{}
	for _, st := range vprobe.Streams {
		byIdx[st.Index] = st
	}
	if byIdx[audio[0].Index].Lang != "eng" || !audio[0].Default {
		t.Errorf("first audio = %+v (%s), want eng default", audio[0], byIdx[audio[0].Index].Lang)
	}
}
