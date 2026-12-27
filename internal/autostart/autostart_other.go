//go:build !windows

package autostart

func get(string) (Status, error) {
	return Status{Supported: false}, nil
}

func enable(string) error {
	return ErrUnsupported
}

func remove(string) (Status, error) {
	return Status{}, nil
}
