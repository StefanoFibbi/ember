package term

// Terminate isn't available on Windows yet: ember doesn't record the claude
// process there.
func Terminate(in Info) error {
	if in.Job != "" {
		return ErrBackground
	}
	return ErrUnsupported
}
