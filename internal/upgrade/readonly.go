package upgrade

import (
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Serve complete trees: Beego and the template loader each need one physical
// directory. Never mirror conf/app.conf, uploads or runtime into a public tree.
func runtimeAssets(root *os.Root, pending map[string][]byte) (map[string]string, error) {
	dirs := map[string]string{}
	for name := range pending {
		if name == "conf/app.conf.example" {
			// Only install reads this file. The live configuration stays put.
			const dir = "runtime/upgrade/incoming/conf"
			if err := privateDir(root, dir); err != nil {
				return nil, err
			}
			file := dir + "/app.conf.example"
			if err := writeFile(root, file, pending[name], 0600); err != nil {
				return nil, err
			}
			dirs[name] = filepath.Join(root.Name(), file)
			continue
		}
		group, _, _ := strings.Cut(name, "/")
		if strings.HasPrefix(name, "conf/lang/") {
			group = "conf/lang"
		}
		if group != "static" && group != "views" && group != "conf/lang" && group != "lib" {
			return nil, fmt.Errorf("未知的只读资源 %s", name)
		}
		if dirs[group] != "" {
			continue
		}
		dir, err := runtimeTree(root, group, pending)
		if err != nil {
			return nil, fmt.Errorf("准备只读资源 %s: %w", group, err)
		}
		dirs[group] = dir
		log.Printf("资源目录 %s 不可写，本次启动使用 %s", group, dir)
	}
	return dirs, nil
}

// Match the target through the confined source FS, including link chains.
// Directory aliases also need newly bundled children missing on disk.
func addLinkedAssets(src fs.FS, alias string, target fs.FileInfo, originals, replacements map[string][]byte) error {
	for rel, data := range originals {
		candidate := rel
		if target.IsDir() {
			candidate = path.Dir(rel)
		}
		for candidate != "." {
			info, err := fs.Stat(src, candidate)
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
			if err == nil && os.SameFile(info, target) {
				replacements[alias+strings.TrimPrefix(rel, candidate)] = data
				break
			}
			if !target.IsDir() {
				break
			}
			candidate = path.Dir(candidate)
		}
	}
	return nil
}

// Only the source may contain links. Its FS is rooted at the resource group,
// so links cannot reach other groups or private files. Materialize their bytes
// as ordinary files. The staged and served trees must be link-free.
func treeDigest(src fs.FS, replacements map[string][]byte, sourceFiles *[]string) (string, error) {
	files := map[string][sha256.Size]byte{}
	if src != nil {
		var originals map[string][]byte
		var visit fs.WalkDirFunc
		visit = func(name string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return err
			}
			if sourceFiles != nil && entry.Type()&fs.ModeSymlink != 0 {
				target, err := fs.Stat(src, name)
				if err != nil {
					return fmt.Errorf("无法安全读取资源链接 %s: %w", name, err)
				}
				if originals == nil {
					originals = maps.Clone(replacements)
				}
				if err := addLinkedAssets(src, name, target, originals, replacements); err != nil {
					return err
				}
				if target.IsDir() {
					for parent := path.Dir(name); ; parent = path.Dir(parent) {
						info, err := fs.Stat(src, parent)
						if err != nil {
							return err
						}
						if os.SameFile(info, target) {
							return fmt.Errorf("资源目录存在循环链接 %q", name)
						}
						if parent == "." {
							break
						}
					}
					return fs.WalkDir(src, name, visit)
				}
				entry = fs.FileInfoToDirEntry(target)
			}
			if !entry.Type().IsRegular() {
				return fmt.Errorf("资源目录中有链接或特殊文件 %q", name)
			}
			if _, ok := replacements[name]; ok {
				return nil
			}
			f, err := src.Open(name)
			if err != nil {
				return err
			}
			defer f.Close()
			sum := sha256.New()
			if _, err := io.Copy(sum, f); err != nil {
				return err
			}
			files[name] = [sha256.Size]byte(sum.Sum(nil))
			if sourceFiles != nil {
				*sourceFiles = append(*sourceFiles, name)
			}
			return nil
		}
		err := fs.WalkDir(src, ".", visit)
		if err != nil {
			return "", err
		}
	}
	for name, data := range replacements {
		files[name] = sha256.Sum256(data)
	}
	h := sha256.New()
	for _, name := range slices.Sorted(maps.Keys(files)) {
		fmt.Fprintf(h, "%q:%x\n", name, files[name])
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

// Preserve the spelling returned by ReadDir, including the parent of a new
// file. Only fold names when the filesystem resolves both to the same entry.
func diskSpelling(src fs.FS, files map[string][]byte) (map[string][]byte, error) {
	dirs := make(map[string][]fs.DirEntry)
	out := make(map[string][]byte, len(files))
	for name, data := range files {
		dir := "."
		for part := range strings.SplitSeq(name, "/") {
			entries, ok := dirs[dir]
			if !ok {
				var err error
				entries, err = fs.ReadDir(src, dir)
				if err != nil && !errors.Is(err, fs.ErrNotExist) {
					return nil, err
				}
				dirs[dir] = entries
			}
			for _, entry := range entries {
				if entry.Name() == part {
					break
				}
				if strings.EqualFold(entry.Name(), part) {
					requested, err := fs.Stat(src, path.Join(dir, part))
					actual, statErr := entry.Info()
					if err == nil && statErr == nil && os.SameFile(requested, actual) {
						part = entry.Name()
						break
					}
				}
			}
			dir = path.Join(dir, part)
		}
		if _, exists := out[dir]; exists {
			return nil, fmt.Errorf("内置资源路径冲突 %s", name)
		}
		out[dir] = data
	}
	return out, nil
}

// Build a new snapshot only when the effective files have changed. Verify
// cached and concurrently created snapshots before using them.
func runtimeTree(root *os.Root, group string, pending map[string][]byte) (string, error) {
	if err := privateDir(root, assetBase); err != nil {
		return "", err
	}
	replacements := map[string][]byte{}
	for name, data := range pending {
		if rel, ok := strings.CutPrefix(name, group+"/"); ok {
			replacements[rel] = data
		}
	}
	var disk fs.FS
	source, err := root.OpenRoot(group)
	if err == nil {
		defer source.Close()
		disk = source.FS()
		replacements, err = diskSpelling(disk, replacements)
		if err != nil {
			return "", err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	var sourceFiles []string
	sum, err := treeDigest(disk, replacements, &sourceFiles)
	if err != nil {
		return "", err
	}
	base := assetBase + "/" + strings.ReplaceAll(group, "/", "-") + "-" + sum
	verify := func(dir string) (string, error) {
		info, err := root.Lstat(dir)
		if err != nil {
			return "", err
		}
		if !info.IsDir() {
			return "", fmt.Errorf("运行副本路径不是目录 %s", dir)
		}
		tree, err := root.OpenRoot(dir)
		if err != nil {
			return "", err
		}
		defer tree.Close()
		actual, err := treeDigest(tree.FS(), nil, nil)
		if err != nil {
			return "", err
		}
		if actual != sum {
			return "", fmt.Errorf("运行副本校验失败 %s", dir)
		}
		return filepath.Join(root.Name(), dir), nil
	}
	// Collection can leave holes, including a missing unsuffixed directory.
	// Look for a valid generation before allocating another complete tree.
	entries, err := fs.ReadDir(root.FS(), assetBase)
	if err != nil {
		return "", err
	}
	occupied := make(map[string]bool)
	for _, entry := range entries {
		candidate := path.Join(assetBase, entry.Name())
		if candidate != base && !(strings.HasPrefix(candidate, base+"-") && generatedTree.MatchString(entry.Name())) {
			continue
		}
		occupied[candidate] = true
		if full, err := verify(candidate); err == nil {
			return full, nil
		} else {
			log.Printf("运行副本不可用，重新构建: %v", err)
		}
	}
	// Choose from the same listing. If a concurrent builder publishes after
	// ReadDir, the rename below will verify its tree instead of skipping it.
	dest := base
	for i := 1; occupied[dest]; i++ {
		dest = base + "-" + strconv.Itoa(i)
	}
	tmp := assetBase + "/.stage-" + rand.Text()
	if err := root.Mkdir(tmp, 0700); err != nil {
		return "", err
	}
	defer root.RemoveAll(tmp)
	for _, rel := range sourceFiles {
		dst := path.Join(tmp, rel)
		if err := root.MkdirAll(path.Dir(dst), 0700); err != nil {
			return "", err
		}
		if err := copyAsset(root, disk, rel, dst); err != nil {
			return "", err
		}
	}
	for rel, data := range replacements {
		dst := path.Join(tmp, rel)
		if err := root.MkdirAll(path.Dir(dst), 0700); err != nil {
			return "", err
		}
		if err := writeFile(root, dst, data, 0600); err != nil {
			return "", err
		}
	}
	if _, err := verify(tmp); err != nil {
		return "", err
	}
	if err := root.Rename(tmp, dest); err != nil {
		if _, statErr := root.Lstat(dest); statErr != nil {
			return "", err
		}
		return verify(dest)
	}
	return filepath.Join(root.Name(), dest), nil
}

func copyAsset(root *os.Root, disk fs.FS, rel, dst string) error {
	src, err := disk.Open(rel)
	if err != nil {
		return err
	}
	defer src.Close()
	out, err := root.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, src)
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	return err
}
