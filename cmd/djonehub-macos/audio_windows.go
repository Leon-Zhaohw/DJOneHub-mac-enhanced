//go:build windows && !cgo

package main

import (
	"errors"
	"fmt"
	"log"
	"math"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/go-ole/go-ole"
	"github.com/moutend/go-wca/pkg/wca"
)


// Windows audio bridge.
//
// The DJI/QDC507 module exposes a USB Audio Class (UAC) interface when its
// USBCFG has the UAC bit set. Windows enumerates it as two endpoints named
// "AC Interface": a capture endpoint (audio coming FROM the module, i.e. the
// remote party's voice) and a render endpoint (audio going INTO the module,
// i.e. our microphone). This router bridges those two endpoints to the
// system default communication device, so a voice call is audible through the
// PC speakers and the PC microphone is transmitted to the far end.
//
// It mirrors the macOS AVAudioEngine route but uses WASAPI in shared mode with
// explicit resampling between the module's fixed 8 kHz mono stream and the
// system device's mix format.

const (
	// 20 ms in 100ns units (WASAPI REFERENCE_TIME)
	audioFrameDuration = wca.REFERENCE_TIME(20 * 10000000)
)

type audioRouter struct {
	mu      sync.Mutex
	running bool

	stopCh   chan struct{}
	stopOnce sync.Once
	wg       sync.WaitGroup

	muted atomic.Bool

	// device names for UI
	devModIn  string // module capture (remote voice)
	devModOut string // module render (our mic into module)
	devSysIn  string // system capture (our mic)
	devSysOut string // system render (speakers)

	// stats
	inFrames   atomic.Int64
	outFrames  atomic.Int64
	inDropped  atomic.Int64
	outDropped atomic.Int64
	farPeak    atomic.Uint32 // float bits
	nearPeak   atomic.Uint32

	lastErr string

	recMu       sync.Mutex
	recording   bool
	recordingTo string
}

func newAudioRouter() *audioRouter { return &audioRouter{} }

func (r *audioRouter) start() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.running {
		return nil
	}

	// COM must be initialized per-thread. We run the whole bridge on dedicated
	// locked OS threads so interface pointers stay valid.
	r.stopCh = make(chan struct{})
	r.stopOnce = sync.Once{}
	r.lastErr = ""

	// Probe device names first (on a short-lived COM thread) for the UI.
	r.mu.Unlock()
	r.refreshDeviceNames()
	r.mu.Lock()

	r.wg.Add(2)
	go r.runBridge(true)  // downlink: module capture -> system render
	go r.runBridge(false) // uplink:   system capture -> module render

	r.running = true
	return nil
}

func (r *audioRouter) stop() {
	r.mu.Lock()
	if !r.running {
		r.mu.Unlock()
		return
	}
	r.running = false
	r.stopOnce.Do(func() { close(r.stopCh) })
	r.mu.Unlock()
	r.wg.Wait()
}

func (r *audioRouter) setMuted(muted bool) { r.muted.Store(muted) }

func (r *audioRouter) isRunning() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.running
}

func (r *audioRouter) state() (bool, float64, float64, string) {
	running := r.isRunning()
	farPeak := float64(math.Float32frombits(r.farPeak.Load()))
	nearPeak := float64(math.Float32frombits(r.nearPeak.Load()))
	errText := ""
	r.mu.Lock()
	errText = r.lastErr
	r.mu.Unlock()
	return running, farPeak, nearPeak, errText
}

func (r *audioRouter) audioStats() map[string]int64 {
	in := r.inFrames.Load()
	out := r.outFrames.Load()
	return map[string]int64{
		"input_callbacks":  in,
		"output_callbacks": out,
		"input_dropped":    r.inDropped.Load(),
		"output_dropped":   r.outDropped.Load(),
		"mod_in_calls":     in,
		"mod_out_calls":    out,
		"mac_in_calls":     in,
		"mac_out_calls":    out,
		"far_ring_used":    0,
	}
}

func (r *audioRouter) audioDevices() map[string]string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return map[string]string{
		"mod_in":  r.devModIn,
		"mod_out": r.devModOut,
		"mac_in":  r.devSysIn,
		"mac_out": r.devSysOut,
	}
}

func (r *audioRouter) live() (float64, float64, float64, float64) {
	return float64(math.Float32frombits(r.farPeak.Load())),
		float64(math.Float32frombits(r.nearPeak.Load())), 0, 0
}

func (r *audioRouter) formats() string {
	return "WASAPI shared · module 8kHz mono f32 · system mix format · linear resample"
}

func (r *audioRouter) formatChanges() string { return "" }

func (r *audioRouter) startRecording() (string, error) {
	return "", errors.New("通话录音仅在 macOS 版本可用")
}

func (r *audioRouter) stopRecording() (string, error) { return "", nil }
func (r *audioRouter) isRecording() bool              { return false }
func (r *audioRouter) recordingPath() string          { return "" }

func logAudioRouterState(*audioRouter) {}

// refreshDeviceNames enumerates endpoints once to fill the UI with the actual
// device names in use.
func (r *audioRouter) refreshDeviceNames() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ole.CoInitializeEx(0, ole.COINIT_MULTITHREADED)
	defer ole.CoUninitialize()

	var en *wca.IMMDeviceEnumerator
	if err := wca.CoCreateInstance(wca.CLSID_MMDeviceEnumerator, 0, wca.CLSCTX_INPROC_SERVER, wca.IID_IMMDeviceEnumerator, &en); err != nil {
		return
	}
	defer en.Release()

	modCapture, modRender := findModuleEndpoints(en)
	if modCapture.dev != nil {
		defer modCapture.dev.Release()
	}
	if modRender.dev != nil {
		defer modRender.dev.Release()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.devModIn = modCapture.name
	r.devModOut = modRender.name
	r.devSysIn = "system default capture"
	r.devSysOut = "system default render"
}

type endpointRef struct {
	dev  *wca.IMMDevice
	name string
	fmt  wca.WAVEFORMATEX
}

// findModuleEndpoints locates the module's UAC capture and render endpoints by
// their "AC Interface" friendly name. Caller owns COM on current thread.
func findModuleEndpoints(en *wca.IMMDeviceEnumerator) (endpointRef, endpointRef) {
	var capRef, renRef endpointRef
	capRef.name = "Microphone (AC Interface)"
	renRef.name = "扬声器 (AC Interface)"

	for _, flow := range []struct {
		dataFlow uint32
		wantCap  bool
	}{{wca.ECapture, true}, {wca.ERender, false}} {
		var col *wca.IMMDeviceCollection
		if err := en.EnumAudioEndpoints(flow.dataFlow, wca.DEVICE_STATE_ACTIVE, &col); err != nil {
			continue
		}
		var count uint32
		col.GetCount(&count)
		for i := uint32(0); i < count; i++ {
			var dev *wca.IMMDevice
			col.Item(i, &dev)
			name := deviceFriendlyName(dev)
			kept := false
			if strings.Contains(name, "AC Interface") {
				var ac *wca.IAudioClient
				if err := dev.Activate(wca.IID_IAudioClient, wca.CLSCTX_INPROC_SERVER, 0, &ac); err == nil {
					var mix *wca.WAVEFORMATEX
					if err := ac.GetMixFormat(&mix); err == nil {
						ref := endpointRef{dev: dev, name: name, fmt: *mix}
						if flow.wantCap {
							if capRef.dev == nil {
								capRef = ref
								kept = true
							}
						} else {
							if renRef.dev == nil {
								renRef = ref
								kept = true
							}
						}
					}
					ac.Release()
				}
			}
			if !kept {
				dev.Release()
			}
		}
		col.Release()
	}
	return capRef, renRef
}

func deviceFriendlyName(dev *wca.IMMDevice) string {
	var ps *wca.IPropertyStore
	if err := dev.OpenPropertyStore(wca.STGM_READ, &ps); err != nil {
		return ""
	}
	defer ps.Release()
	var v wca.PROPVARIANT
	if err := ps.GetValue(&wca.PKEY_Device_FriendlyName, &v); err != nil {
		return ""
	}
	defer v.Clear()
	return v.String()
}

// runBridge runs one direction of the audio bridge on a dedicated COM thread.
// downlink==true: module capture -> system render (remote voice to speakers)
// downlink==false: system capture -> module render (mic to module)
func (r *audioRouter) runBridge(downlink bool) {
	defer r.wg.Done()
	defer func() {
		if v := recover(); v != nil {
			log.Printf("windows audio bridge (%v) panic recovered: %v", downlink, v)
			r.mu.Lock()
			r.lastErr = fmt.Sprintf("audio bridge panic: %v", v)
			r.running = false
			r.mu.Unlock()
		}
	}()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ole.CoInitializeEx(0, ole.COINIT_MULTITHREADED)
	defer ole.CoUninitialize()

	if err := r.runBridgeInner(downlink); err != nil {
		log.Printf("windows audio bridge (%v) stopped: %v", downlink, err)
		r.mu.Lock()
		r.lastErr = err.Error()
		r.mu.Unlock()
	}
}

func (r *audioRouter) runBridgeInner(downlink bool) error {
	var en *wca.IMMDeviceEnumerator
	if err := wca.CoCreateInstance(wca.CLSID_MMDeviceEnumerator, 0, wca.CLSCTX_INPROC_SERVER, wca.IID_IMMDeviceEnumerator, &en); err != nil {
		return fmt.Errorf("create enumerator: %w", err)
	}
	defer en.Release()

	capRef, modRender := findModuleEndpoints(en)
	if capRef.dev == nil || modRender.dev == nil {
		return errors.New("module UAC endpoints not found (check USBCFG UAC bit)")
	}

	var capDev, renDev *wca.IMMDevice
	if downlink {
		capDev = capRef.dev
		if err := en.GetDefaultAudioEndpoint(wca.ERender, wca.ECommunications, &renDev); err != nil {
			if err := en.GetDefaultAudioEndpoint(wca.ERender, wca.EConsole, &renDev); err != nil {
				return fmt.Errorf("default render device: %w", err)
			}
		}
	} else {
		if err := en.GetDefaultAudioEndpoint(wca.ECapture, wca.ECommunications, &capDev); err != nil {
			if err := en.GetDefaultAudioEndpoint(wca.ECapture, wca.EConsole, &capDev); err != nil {
				return fmt.Errorf("default capture device: %w", err)
			}
		}
		renDev = modRender.dev
	}

	// Release every device pointer we own when the bridge stops.
	defer capRef.dev.Release()
	defer modRender.dev.Release()
	seen := map[*wca.IMMDevice]bool{capRef.dev: true, modRender.dev: true}
	if capDev != nil && !seen[capDev] {
		defer capDev.Release()
	}
	if renDev != nil && !seen[renDev] {
		defer renDev.Release()
	}

	capClient, capFmt, err := openCapture(capDev, false)
	if err != nil {
		return fmt.Errorf("open capture: %w", err)
	}

	renClient, renFmt, err := openRender(renDev)
	if err != nil {
		capClient.Stop()
		capClient.Release()
		return fmt.Errorf("open render: %w", err)
	}

	var capBuf *wca.IAudioCaptureClient
	if err := capClient.GetService(wca.IID_IAudioCaptureClient, &capBuf); err != nil {
		capClient.Stop()
		capClient.Release()
		renClient.Stop()
		renClient.Release()
		return fmt.Errorf("capture service: %w", err)
	}

	var renBuf *wca.IAudioRenderClient
	if err := renClient.GetService(wca.IID_IAudioRenderClient, &renBuf); err != nil {
		capBuf.Release()
		capClient.Stop()
		capClient.Release()
		renClient.Stop()
		renClient.Release()
		return fmt.Errorf("render service: %w", err)
	}

	// Explicit, ordered cleanup: STOP clients first, then release child
	// interfaces, then release the clients and devices. Deferring these as
	// separate statements would run them LIFO (Release before Stop) and crash.
	defer func() {
		func() {
			defer func() { recover() }()
			capClient.Stop()
		}()
		func() {
			defer func() { recover() }()
			renClient.Stop()
		}()
		capBuf.Release()
		renBuf.Release()
		capClient.Release()
		renClient.Release()
	}()

	capClient.Start()
	renClient.Start()

	// Sample rate / channel conversion state.
	res := newResampler(capFmt.NSamplesPerSec, uint32(capFmt.NChannels), renFmt.NSamplesPerSec, uint32(renFmt.NChannels))

	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-r.stopCh:
			return nil
		case <-tick.C:
		}

		// Drain all available capture packets into the resampler input.
		for {
			var pkts uint32
			pe := capBuf.GetNextPacketSize(&pkts)
			if pe != nil || pkts == 0 {
				break
			}
			var data *byte
			var frames uint32
			var flags uint32
			be := capBuf.GetBuffer(&data, &frames, &flags, nil, nil)
			if be != nil {
				break
			}
			if frames > 0 && data != nil {
				bytes := int(frames) * int(capFmt.NBlockAlign)
				pcm := unsafe.Slice(data, bytes)
				samples := decodePCM(pcm, capFmt)
				res.push(samples)
				if downlink {
					r.inFrames.Add(int64(frames))
					r.updatePeak(&r.nearPeak, samples)
				} else {
					r.inFrames.Add(int64(frames))
					r.updatePeak(&r.farPeak, samples)
				}
			}
			capBuf.ReleaseBuffer(frames)
		}

		// Produce render frames from the resampler.
		var padding uint32
		if err := renClient.GetCurrentPadding(&padding); err != nil {
			continue
		}
		var bufSize uint32
		renClient.GetBufferSize(&bufSize)
		available := bufSize - padding
		if available == 0 {
			continue
		}
		wantFrames := available
		if wantFrames > 480 {
			wantFrames = 480 // cap per tick to ~10ms
		}
		var dst *byte
		ge := renBuf.GetBuffer(wantFrames, &dst)
		if ge != nil {
			continue
		}
		outSamples := res.pop(wantFrames)
		if r.muted.Load() && !downlink {
			for i := range outSamples {
				outSamples[i] = 0
			}
		}
		encodePCM(unsafe.Slice(dst, int(wantFrames)*int(renFmt.NBlockAlign)), outSamples, renFmt)
		renBuf.ReleaseBuffer(wantFrames, 0)
		if downlink {
			r.outFrames.Add(int64(wantFrames))
		} else {
			r.outFrames.Add(int64(wantFrames))
		}
	}
}

func (r *audioRouter) updatePeak(dst *atomic.Uint32, samples []float32) {
	var peak float32
	for _, s := range samples {
		a := s
		if a < 0 {
			a = -a
		}
		if a > peak {
			peak = a
		}
	}
	cur := math.Float32frombits(dst.Load())
	if peak > cur {
		dst.Store(math.Float32bits(peak))
	} else {
		// slow decay
		dst.Store(math.Float32bits(cur * 0.96))
	}
}

func openCapture(dev *wca.IMMDevice, loopback bool) (*wca.IAudioClient, wca.WAVEFORMATEX, error) {
	var ac *wca.IAudioClient
	if err := dev.Activate(wca.IID_IAudioClient, wca.CLSCTX_INPROC_SERVER, 0, &ac); err != nil {
		return nil, wca.WAVEFORMATEX{}, err
	}
	var mix *wca.WAVEFORMATEX
	if err := ac.GetMixFormat(&mix); err != nil {
		ac.Release()
		return nil, wca.WAVEFORMATEX{}, err
	}
	fmtCopy := *mix
	var flags uint32
	if loopback {
		flags = wca.AUDCLNT_STREAMFLAGS_LOOPBACK
	}
	if err := ac.Initialize(wca.AUDCLNT_SHAREMODE_SHARED, flags, audioFrameDuration, 0, mix, nil); err != nil {
		ac.Release()
		return nil, wca.WAVEFORMATEX{}, err
	}
	return ac, fmtCopy, nil
}

func openRender(dev *wca.IMMDevice) (*wca.IAudioClient, wca.WAVEFORMATEX, error) {
	var ac *wca.IAudioClient
	if err := dev.Activate(wca.IID_IAudioClient, wca.CLSCTX_INPROC_SERVER, 0, &ac); err != nil {
		return nil, wca.WAVEFORMATEX{}, err
	}
	var mix *wca.WAVEFORMATEX
	if err := ac.GetMixFormat(&mix); err != nil {
		ac.Release()
		return nil, wca.WAVEFORMATEX{}, err
	}
	fmtCopy := *mix
	if err := ac.Initialize(wca.AUDCLNT_SHAREMODE_SHARED, 0, audioFrameDuration, 0, mix, nil); err != nil {
		ac.Release()
		return nil, wca.WAVEFORMATEX{}, err
	}
	return ac, fmtCopy, nil
}

// --- PCM helpers -----------------------------------------------------------
// All bindings in this bridge are float32; both module endpoints and system
// mix formats report tag=3 (IEEE float) or 0xFFFE (extensible float). We decode
// interleaved float32 and collapse to mono by averaging channels.

func isFloatFormat(f wca.WAVEFORMATEX) bool {
	return f.WFormatTag == wca.WAVE_FORMAT_PCM && f.WBitsPerSample == 32 ||
		f.WFormatTag == 3 ||
		(f.WFormatTag == 0xFFFE && f.WBitsPerSample == 32)
}

func decodePCM(pcm []byte, f wca.WAVEFORMATEX) []float32 {
	ch := int(f.NChannels)
	if ch < 1 {
		return nil
	}
	if f.WFormatTag == wca.WAVE_FORMAT_PCM && f.WBitsPerSample == 16 {
		frames := len(pcm) / (ch * 2)
		out := make([]float32, frames)
		for i := 0; i < frames; i++ {
			var sum int32
			for c := 0; c < ch; c++ {
				sum += int32(int16(leUint16(pcm[(i*ch+c)*2:])))
			}
			out[i] = float32(sum) / float32(ch*32768)
		}
		return out
	}
	// default: float32 little-endian
	frames := len(pcm) / (ch * 4)
	out := make([]float32, frames)
	for i := 0; i < frames; i++ {
		var sum float32
		for c := 0; c < ch; c++ {
			bits := leUint32(pcm[(i*ch+c)*4:])
			sum += math.Float32frombits(bits)
		}
		out[i] = sum / float32(ch)
	}
	return out
}

func encodePCM(dst []byte, samples []float32, f wca.WAVEFORMATEX) {
	ch := int(f.NChannels)
	if ch < 1 {
		return
	}
	if f.WFormatTag == wca.WAVE_FORMAT_PCM && f.WBitsPerSample == 16 {
		for i := 0; i < len(samples) && i*ch*2+1 < len(dst); i++ {
			v := samples[i]
			if v > 1 {
				v = 1
			}
			if v < -1 {
				v = -1
			}
			s16 := int16(v * 32767)
			for c := 0; c < ch; c++ {
				putLeUint16(dst[(i*ch+c)*2:], uint16(s16))
			}
		}
		return
	}
	for i := 0; i < len(samples) && i*ch*4+3 < len(dst); i++ {
		bits := math.Float32bits(samples[i])
		for c := 0; c < ch; c++ {
			putLeUint32(dst[(i*ch+c)*4:], bits)
		}
	}
}

func leUint16(b []byte) uint16 { return uint16(b[0]) | uint16(b[1])<<8 }
func leUint32(b []byte) uint32 {
	return uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 | uint32(b[3])<<24
}
func putLeUint16(b []byte, v uint16) { b[0] = byte(v); b[1] = byte(v >> 8) }
func putLeUint32(b []byte, v uint32) {
	b[0] = byte(v)
	b[1] = byte(v >> 8)
	b[2] = byte(v >> 16)
	b[3] = byte(v >> 24)
}

// resampler converts mono float samples from one rate to another using linear
// interpolation. A small ring buffer accumulates input; pop() produces exactly
// the requested number of output frames (silence if input is exhausted).
type resampler struct {
	inRate  uint32
	outRate uint32
	buf     []float32
	pos     float64 // read position in input-rate samples (fractional)
}

func newResampler(inRate, inCh, outRate, outCh uint32) *resampler {
	if inRate == 0 {
		inRate = 8000
	}
	if outRate == 0 {
		outRate = inRate
	}
	return &resampler{inRate: inRate, outRate: outRate}
}

func (r *resampler) push(samples []float32) {
	r.buf = append(r.buf, samples...)
	// Keep bounded: drop oldest if too large (~1s).
	if len(r.buf) > int(r.inRate)*2 {
		extra := len(r.buf) - int(r.inRate)*2
		r.buf = r.buf[extra:]
		if r.pos > float64(extra) {
			r.pos -= float64(extra)
		} else {
			r.pos = 0
		}
	}
}

func (r *resampler) pop(frames uint32) []float32 {
	out := make([]float32, frames)
	ratio := float64(r.inRate) / float64(r.outRate)
	for i := uint32(0); i < frames; i++ {
		idx := r.pos
		i0 := int(idx)
		if i0 >= len(r.buf) {
			break
		}
		frac := idx - float64(i0)
		v0 := r.buf[i0]
		v1 := v0
		if i0+1 < len(r.buf) {
			v1 = r.buf[i0+1]
		}
		out[i] = v0 + (v1-v0)*float32(frac)
		r.pos += ratio
	}
	// Compact consumed input.
	consume := int(r.pos)
	if consume > 0 && consume <= len(r.buf) {
		r.buf = r.buf[consume:]
		r.pos -= float64(consume)
	}
	return out
}
