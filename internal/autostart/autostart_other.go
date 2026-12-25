//go:build !windows

package autostart

func get() (Status, error) {
	return Status{Supported: false}, nil
}

func enable(string) error {
	return ErrUnsupported
}

func disable() error {
	return nil
}
