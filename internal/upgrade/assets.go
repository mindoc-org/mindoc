// Package upgrade handles the on-disk part of a MinDoc upgrade before serving requests.
package upgrade

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

// Defaults is set only by packaged builds. Source checkouts manage assets with Git.
var Defaults fs.FS

//go:embed stock.json
var stockJSON []byte

func digest(data []byte) string {
	if bytes.IndexByte(data, 0) == -1 && bytes.Contains(data, []byte("\r\n")) {
		data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// Write a whole file beside its destination before replacing it. A retry can
// distinguish both the old and the new stock file without a separate journal.
func writeFile(root *os.Root, name string, data []byte, mode fs.FileMode) error {
	tmp := path.Join(path.Dir(name), ".mindoc-"+rand.Text())
	f, err := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	defer root.Remove(tmp)
	_, err = f.Write(data)
	if closeErr := f.Close(); err != nil {
		return err
	} else if closeErr != nil {
		return closeErr
	}
	err = root.Rename(tmp, name)
	// A file bind-mounted on Linux can have a writable parent. Only the
	// final rename reports that the mount point cannot be replaced.
	if runtime.GOOS == "linux" && errors.Is(err, syscall.EBUSY) {
		return fmt.Errorf("%w: %w", errMountedFile, err)
	}
	return err
}

var errMountedFile = errors.New("无法替换挂载的资源文件")

func privateDir(root *os.Root, dir string) error {
	prefix := ""
	for part := range strings.SplitSeq(dir, "/") {
		prefix = path.Join(prefix, part)
		if err := root.Mkdir(prefix, 0700); err != nil && !errors.Is(err, fs.ErrExist) {
			return err
		}
		info, err := root.Lstat(prefix)
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return fmt.Errorf("备份路径必须是独立目录 %s", prefix)
		}
	}
	return nil
}

func readOnly(err error) bool {
	return errors.Is(err, fs.ErrPermission) || errors.Is(err, syscall.EROFS)
}

// Only redirect writes of bundled files. A failed read, an invalid path or a
// failed archive quarantine must still prevent startup.
func syncAssets(root *os.Root, src fs.FS, known map[string][]string, pending map[string][]byte) error {
	blocked := map[string]bool{}
	install := func(name string, data []byte, mode fs.FileMode) error {
		if !blocked[path.Dir(name)] {
			err := writeFile(root, name, data, mode)
			if !readOnly(err) && !errors.Is(err, errMountedFile) {
				return err
			}
		}
		// Only a fresh install consumes the example. An existing site
		// must not need a private snapshot just to refresh this file.
		if name == "conf/app.conf.example" {
			if _, err := root.Stat("conf/app.conf"); err == nil {
				return nil
			}
		}
		pending[name] = data
		return nil
	}
	return fs.WalkDir(src, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if name == "." {
			return nil
		}
		info, err := root.Lstat(name)
		missing := errors.Is(err, fs.ErrNotExist)
		if err != nil && !missing {
			return err
		}
		if entry.IsDir() {
			if missing {
				if !blocked[path.Dir(name)] {
					err := root.Mkdir(name, 0755)
					if errors.Is(err, fs.ErrExist) {
						// Another startup may have installed this directory.
						if info, e := root.Lstat(name); e == nil && info.IsDir() {
							return nil
						}
					}
					if !readOnly(err) {
						return err
					}
				}
				blocked[name] = true
				return nil
			}
			if !info.IsDir() {
				log.Printf("保留自定义路径 %s，请手动检查该目录的新版资源", name)
				return fs.SkipDir
			}
			return nil
		}
		if name == "conf/app.conf" || strings.HasPrefix(name, "uploads/") {
			return nil
		}
		data, err := fs.ReadFile(src, name)
		if err != nil {
			return err
		}
		if missing {
			return install(name, data, 0644)
		}
		if info.Mode().IsRegular() {
			current, err := root.ReadFile(name)
			if err != nil {
				return err
			}
			if bytes.Equal(current, data) {
				return nil
			}
			sum := digest(current)
			if sum == digest(data) {
				return nil
			}
			if slices.Contains(known[name], sum) {
				return install(name, data, info.Mode().Perm())
			}
		}
		// An unrecognised file, link or theme is never replaced in place.
		if err := saveIncoming(root, name, data); err != nil {
			log.Printf("保留自定义资源 %s，未能保存供合并的新版文件: %v", name, err)
		}
		return nil
	})
}

func saveIncoming(root *os.Root, name string, data []byte) error {
	candidate := "runtime/upgrade/incoming/" + name
	if err := privateDir(root, path.Dir(candidate)); err != nil {
		return err
	}
	if prev, err := root.ReadFile(candidate); err == nil && bytes.Equal(prev, data) {
		return nil
	}
	if err := writeFile(root, candidate, data, 0600); err != nil {
		return err
	}
	log.Printf("保留自定义资源 %s，新版文件供合并 %s", name, candidate)
	return nil
}

// Quarantine old shared Markdown archives, including across Docker volumes.
// Never remove the original until a complete private copy is durable.
func archiveExports(root *os.Root) error {
	uploads, err := os.OpenRoot(filepath.Join(root.Name(), "uploads"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer uploads.Close()
	books, err := fs.ReadDir(uploads.FS(), "books")
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, book := range books {
		id, err := strconv.Atoi(book.Name())
		if err != nil || id <= 0 || strconv.Itoa(id) != book.Name() {
			continue
		}
		// Windows directory junctions report ModeIrregular, not ModeSymlink.
		if book.Type()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
			return fmt.Errorf("请检查旧导出目录链接 uploads/books/%d", id)
		}
		if !book.IsDir() {
			continue
		}
		name := "books/" + book.Name() + "/book.zip"
		info, err := uploads.Lstat(name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("请检查非普通导出文件 uploads/%s", name)
		}
		if err := archiveFile(root, uploads, name, book.Name()); err != nil {
			return err
		}
	}
	return nil
}

func archiveFile(root, uploads *os.Root, name, id string) error {
	const dir = "runtime/upgrade/legacy-exports"
	if err := privateDir(root, dir); err != nil {
		return err
	}
	src, err := uploads.Open(name)
	if err != nil {
		return err
	}
	defer src.Close()
	dstName := dir + "/" + id + "-" + rand.Text() + ".zip"
	dst, err := root.OpenFile(dstName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, src)
	if err == nil {
		err = dst.Sync()
	}
	if closeErr := dst.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = root.Remove(dstName)
		return err
	}
	if err := src.Close(); err != nil {
		_ = root.Remove(dstName)
		return err
	}
	if err := uploads.Remove(name); err != nil {
		// A read-only upload volume can fail on every container restart.
		// Remove only our duplicate while the original is still present.
		if _, statErr := uploads.Lstat(name); statErr == nil {
			_ = root.Remove(dstName)
		}
		return err
	}
	log.Printf("已将旧导出包 uploads/%s 移到 %s", name, dstName)
	return nil
}

func Prepare(dir string) (map[string]string, *os.File, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()
	if Defaults != nil {
		// A writable subdirectory may be inside a group that also needs a
		// snapshot. Never let another process scan our temporary files.
		if err := root.Mkdir("runtime", 0700); err != nil && !errors.Is(err, fs.ErrExist) {
			return nil, nil, err
		}
		publish, err := publicationHandle(root)
		if err != nil {
			return nil, nil, err
		}
		defer publish.Close()
		if err := lockFile(publish, true, false); err != nil {
			return nil, nil, err
		}
	}
	if err := archiveExports(root); err != nil {
		return nil, nil, fmt.Errorf("隔离旧导出包: %w", err)
	}
	if Defaults != nil {
		var known map[string][]string
		if err := json.Unmarshal(stockJSON, &known); err != nil {
			return nil, nil, err
		}
		pending := map[string][]byte{}
		if err := syncAssets(root, Defaults, known, pending); err != nil {
			return nil, nil, fmt.Errorf("同步内置资源: %w", err)
		}
		return prepareRuntimeAssets(root, pending)
	}
	return nil, nil, nil
}
