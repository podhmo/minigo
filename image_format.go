package minigo

import (
	"image"

	"github.com/podhmo/minigo/internal/runtime"
)

// pngAwareImageFunc delays the mirror of image/png's init registration
// until image.Decode or image.DecodeConfig is really called. Merely
// loading image or image/png must not initialize image: Engine.Package's
// lazy contract and ModeSource inspection both depend on that boundary.
func (e *Engine) pngAwareImageFunc(fn runtime.Value, name string) runtime.Value {
	target := any(image.Decode)
	if name == "DecodeConfig" {
		target = image.DecodeConfig
	}
	return &runtime.BuiltinFunc{Name: "image." + name, Target: target, Fn: func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		if err := e.registerPNGFormat(vc); err != nil {
			return nil, err
		}
		return vc.Call(fn, args)
	}}
}

// registerPNGFormat mirrors image/png's init side effect for the
// source-interpreted image package. The host binding runs host png code,
// whose init registration only reaches the host image registry; the
// script registry needs the bound Decode pair registered separately.
func (e *Engine) registerPNGFormat(vc runtime.VMCaller) error {
	e.pngFormatMu.Lock()
	defer e.pngFormatMu.Unlock()

	e.mu.Lock()
	if e.pngFormatRegistered || !e.pngFormatRequested {
		e.mu.Unlock()
		return nil
	}
	img := e.pkgs["image"]
	png := e.pkgs["image/png"]
	if img == nil || img.Index == nil || png == nil || png.Index != nil {
		e.mu.Unlock()
		return nil
	}
	e.mu.Unlock()

	decode, okDecode := png.Globals.Get("Decode")
	decodeConfig, okConfig := png.Globals.Get("DecodeConfig")
	if !okDecode || !okConfig {
		return nil
	}
	register, err := runtime.MemberV(img, "RegisterFormat", e.materialize, nil)
	if err != nil {
		return err
	}
	if _, err := vc.Call(register, []runtime.Value{"png", "\x89PNG\r\n\x1a\n", decode, decodeConfig}); err != nil {
		return err
	}
	e.mu.Lock()
	e.pngFormatRegistered = true
	e.mu.Unlock()
	return nil
}
