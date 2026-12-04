package term

// claudeTTY: Windows consoles have no tty device to switch to.
func claudeTTY() (int, string) { return 0, "" }
