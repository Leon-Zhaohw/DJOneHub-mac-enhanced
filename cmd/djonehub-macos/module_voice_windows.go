//go:build windows && !cgo

package main

import (
	"net/http"
	"time"
)

// On Windows the module's USB audio (UAC) is exposed directly to the system
// as standard "AC Interface" endpoints. There is no separate module-side
// voice route to provision (that macOS-specific QPCMV/QDAI path is handled by
// module_voice_upstream.go). Call audio is handled by the WASAPI bridge in
// audio_windows.go, so these hooks are intentionally no-ops that report ready.

func (a *app) kickModuleVoice() {}

func (a *app) ensureModuleVoiceRoute() error { return nil }

func (a *app) ensureModuleVoiceRouteBudgeted(_ time.Duration) error { return nil }

func (a *app) stopModuleVoiceRoute() {}

func (a *app) voiceStatus() map[string]any {
	running := false
	if a.audio != nil {
		running = a.audio.isRunning()
	}
	return map[string]any{
		"ready":  true,
		"detail": "Windows UAC audio via WASAPI bridge",
		"running": running,
	}
}

func (a *app) voiceStatusAPI(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, a.voiceStatus())
}

func (a *app) voiceProvisionAPI(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ready": true, "detail": "UAC audio is provided by the module USB composition; no provisioning needed",
	})
}

func (a *app) voiceStartAPI(w http.ResponseWriter, _ *http.Request) {
	if a.audio == nil {
		writeError(w, http.StatusBadGateway, "通话音频不可用")
		return
	}
	if err := a.audio.start(); err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"running": true})
}

func (a *app) voiceStopAPI(w http.ResponseWriter, _ *http.Request) {
	if a.audio != nil {
		a.audio.stop()
	}
	writeJSON(w, http.StatusOK, map[string]bool{"stopped": true})
}
