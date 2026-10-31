// Package hdr — перевод HDR-кадров в SDR для статичных превью (постер тайтла,
// кадр для обложки, спрайт перемотки). JPEG не умеет HDR, а «как есть»
// 10-битный BT.2020/PQ кадр выходит блёклым, Dolby Vision профиля 5 (IPTPQc2,
// без совместимого базового слоя) — зелёно-фиолетовым. На само ВОСПРОИЗВЕДЕНИЕ
// пакет не влияет: видео уходит клиенту без изменений.
//
// Основной путь — libplacebo (применяет RPU Dolby Vision + тонмаппинг) через
// Vulkan; в контейнере без GPU это программный lavapipe (mesa-vulkan-drivers).
// Нет Vulkan — запасной zscale+tonemap на CPU: годится для PQ/HLG (в т.ч. базовый
// слой DV 8.1/8.4), но не для DV 5 — тот остаётся как раньше.
package hdr

import (
	"context"
	"encoding/json"
	"os/exec"
	"sync"
	"time"
)

// Kind — динамический диапазон первого видеопотока.
type Kind int

const (
	SDR Kind = iota
	PQ       // HDR10 / HDR10+ (smpte2084)
	HLG      // arib-std-b67
	DolbyVision
)

// DV-поток несёт и базовый слой: для 8.1/8.4 он PQ/HLG — запасной путь ему
// подходит; для 5 базового слоя нет (transfer не размечен).
type Info struct {
	Kind      Kind
	Base      Kind // для DolbyVision — разметка базового слоя (SDR = нет совместимого)
	DVProfile int  // профиль Dolby Vision (5, 7, 8…); 0 — не DV
}

// Name — короткое имя для API клиентов: "sdr" | "hdr10" | "hlg" | "dv".
func (k Kind) Name() string {
	switch k {
	case PQ:
		return "hdr10"
	case HLG:
		return "hlg"
	case DolbyVision:
		return "dv"
	}
	return "sdr"
}

// Detect читает разметку цвета и DOVI-конфигурацию первого видеопотока.
// Ошибка ffprobe → SDR: превью строится по-старому, ничего не ломается.
func Detect(ctx context.Context, path string) Info {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-select_streams", "v:0",
		"-show_entries", "stream=color_transfer:stream_side_data=dv_profile",
		"-of", "json", path).Output()
	if err != nil {
		return Info{}
	}
	return parseProbe(out)
}

func parseProbe(out []byte) Info {
	var p struct {
		Streams []struct {
			ColorTransfer string `json:"color_transfer"`
			SideData      []struct {
				DVProfile *int `json:"dv_profile"`
			} `json:"side_data_list"`
		} `json:"streams"`
	}
	if json.Unmarshal(out, &p) != nil || len(p.Streams) == 0 {
		return Info{}
	}
	st := p.Streams[0]
	base := SDR
	switch st.ColorTransfer {
	case "smpte2084":
		base = PQ
	case "arib-std-b67":
		base = HLG
	}
	for _, sd := range st.SideData {
		if sd.DVProfile != nil {
			return Info{Kind: DolbyVision, Base: base, DVProfile: *sd.DVProfile}
		}
	}
	return Info{Kind: base, Base: base}
}

// SDR-цель для обоих путей: BT.709, limited range, 8 бит.
const (
	placeboChain = "format=yuv420p10le,hwupload," +
		"libplacebo=tonemapping=auto:colorspace=bt709:color_primaries=bt709:color_trc=bt709:range=tv:format=yuv420p," +
		"hwdownload,format=yuv420p"
	zscaleChain = "zscale=t=linear:npl=100,format=gbrpf32le,zscale=p=bt709," +
		"tonemap=tonemap=hable:desat=0,zscale=t=bt709:m=bt709:r=tv,format=yuv420p"
)

var placeboArgs = []string{"-init_hw_device", "vulkan=vk", "-filter_hw_device", "vk"}

var (
	vulkanOnce sync.Once
	vulkanOK   bool
)

// vulkanAvailable — один пробный прогон libplacebo на крошечном кадре.
func vulkanAvailable() bool {
	vulkanOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		args := append(append([]string{"-v", "error"}, placeboArgs...),
			"-f", "lavfi", "-i", "color=c=black:s=16x16:d=0.04",
			"-vf", placeboChain, "-frames:v", "1", "-f", "null", "-")
		vulkanOK = exec.CommandContext(ctx, "ffmpeg", args...).Run() == nil
	})
	return vulkanOK
}

// ToSDR возвращает глобальные аргументы ffmpeg (ставить ДО -i) и фрагмент
// цепочки фильтров, переводящий кадр в SDR. Пустой фрагмент — фильтр не нужен
// (SDR) или недоступен (DV 5 без Vulkan). Фрагмент ставить ПОСЛЕ уменьшения
// кадра: тонмаппинг маленького кадра дешевле, а RPU Dolby Vision идёт с кадром
// как side data и масштабирование её не теряет.
func ToSDR(info Info) (globalArgs []string, vf string) {
	if info.Kind == SDR {
		return nil, ""
	}
	if vulkanAvailable() {
		return append([]string(nil), placeboArgs...), placeboChain
	}
	if info.Base == PQ || info.Base == HLG {
		return nil, zscaleChain
	}
	return nil, ""
}

// Chain склеивает фильтры через запятую, пропуская пустые.
func Chain(parts ...string) string {
	s := ""
	for _, p := range parts {
		if p == "" {
			continue
		}
		if s != "" {
			s += ","
		}
		s += p
	}
	return s
}
