package hooks

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
	"unicode/utf8"
)

const maxStatusConfig = 4 << 20

var (
	errConfigShape   = errors.New("Hook 配置格式不兼容，已保留原文件。")
	errConfigChanged = errors.New("Hook 配置已被其他程序修改，请重试。")
	statusEditMu     sync.Mutex
)

// Preserve the order and raw JSON of unrelated settings (including large
// numbers and literal environment expressions). Reject ambiguous keys.
type statusObject struct {
	keys        []string
	values      map[string]json.RawMessage
	open, close []byte
	prefix      map[string][]byte // original key spelling and whitespace
}

func parseStatusObject(data []byte) (statusObject, error) {
	obj := statusObject{values: make(map[string]json.RawMessage), prefix: make(map[string][]byte),
		open: []byte("{"), close: []byte("\n}")}
	if data == nil {
		return obj, nil
	}
	if !utf8.Valid(data) || !json.Valid(data) {
		return obj, errConfigShape
	}
	d := json.NewDecoder(bytes.NewReader(data))
	if first, _ := d.Token(); first != json.Delim('{') {
		return obj, errConfigShape
	}
	offset := d.InputOffset()
	obj.open = data[:offset]
	for d.More() {
		key, err := d.Token()
		k, ok := key.(string)
		var value json.RawMessage
		if err != nil || !ok || obj.values[k] != nil || d.Decode(&value) != nil {
			return obj, errConfigShape
		}
		end := d.InputOffset()
		prefix := data[offset : end-int64(len(value))]
		if len(obj.keys) > 0 {
			prefix = prefix[bytes.IndexByte(prefix, ',')+1:]
		}
		obj.prefix[k] = prefix
		offset = end
		obj.set(k, value)
	}
	obj.close = data[offset:]
	return obj, nil
}

func (obj *statusObject) set(key string, value json.RawMessage) {
	if _, ok := obj.values[key]; !ok {
		obj.keys = append(obj.keys, key)
	}
	obj.values[key] = value
}

func (obj statusObject) encode() []byte {
	var out bytes.Buffer
	out.Write(obj.open)
	for _, k := range obj.keys {
		value := obj.values[k]
		if value == nil {
			continue
		}
		if out.Len() > len(obj.open) {
			out.WriteByte(',')
		}
		if prefix, ok := obj.prefix[k]; ok {
			out.Write(prefix)
		} else {
			key, _ := json.Marshal(k)
			out.WriteString("\n  ")
			out.Write(key)
			out.WriteString(": ")
		}
		out.Write(value)
	}
	out.Write(obj.close)
	return out.Bytes()
}

// Missing is distinct from an empty, malformed or redirected file. Never
// follow a config link to a different file or read an unbounded payload.
func readStatusConfig(path string) ([]byte, error) {
	if path == "" || !localVolume(filepath.VolumeName(path)) {
		return nil, errConfigShape
	}
	parent, err := os.Lstat(filepath.Dir(path))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil || !parent.IsDir() || parent.Mode()&os.ModeSymlink != 0 {
		return nil, errConfigShape
	}
	st, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil || !st.Mode().IsRegular() || st.Size() > maxStatusConfig {
		return nil, errConfigShape
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if opened, err := f.Stat(); err != nil || !os.SameFile(st, opened) {
		return nil, errConfigChanged
	}
	data, err := io.ReadAll(io.LimitReader(f, maxStatusConfig+1))
	if err != nil || len(data) > maxStatusConfig {
		return nil, errConfigShape
	}
	return data, nil
}

// An uninstaller may leave only {"hooks":{}} in a shared profile.
// A real command or separate application marker still wins in discovery.
func emptyHookStub(data []byte) bool {
	if len(data) > 256 {
		return false
	}
	var v map[string]map[string]json.RawMessage
	if json.Unmarshal(data, &v) != nil {
		return false
	}
	return len(v) == 1 && v["hooks"] != nil && len(v["hooks"]) == 0
}

// The backup stays beside the user's config, outside Orbit's data/export
// directories. It is never reused or replaced by a later operation.
func backupStatusConfig(path string, original []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".orbit-*.bak")
	if err != nil {
		return err
	}
	_, err = f.Write(original)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}
	return err
}

// Stage beside the target. For a new file, Link publishes only if the
// destination still does not exist. For updates, recheck before replacing.
func saveStatusConfig(path string, original, data []byte) error {
	if len(data) > maxStatusConfig || !json.Valid(data) {
		return errConfigShape
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".orbit-status-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	current, err := readStatusConfig(path)
	if err != nil || (current == nil) != (original == nil) || !bytes.Equal(current, original) {
		return errConfigChanged
	}
	if original == nil {
		return os.Link(tmp.Name(), path)
	}
	if err := backupStatusConfig(path, original); err != nil {
		return err
	}
	current, err = readStatusConfig(path)
	if err != nil || !bytes.Equal(current, original) {
		return errConfigChanged
	}
	return os.Rename(tmp.Name(), path)
}

func editStatusHooks(agent, exe string, install bool) (string, error) {
	if extendedClients[agent].config == "" {
		return "", errors.New("此客户端由独立状态桥接器接入，Orbit 不修改其配置。")
	}
	path := ConfigPath(agent)
	if install && !validStatusExe(exe) {
		return path, errors.New("需要本地 Orbit 可执行文件的绝对路径。")
	}
	statusEditMu.Lock()
	defer statusEditMu.Unlock()
	data, err := readStatusConfig(path)
	if err != nil || data == nil && !install {
		return path, err
	}
	next, err := updateStatusHooks(data, agent, exe, install)
	if err != nil || bytes.Equal(data, next) {
		return path, err
	}
	return path, saveStatusConfig(path, data, next)
}
