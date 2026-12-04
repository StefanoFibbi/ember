//go:build !darwin

package term

func focusNative(in Info) error { return ErrUnsupported }

func activateApp(in Info) error { return ErrUnsupported }

func typeNative(in Info, text string) error { return ErrUnsupported }
