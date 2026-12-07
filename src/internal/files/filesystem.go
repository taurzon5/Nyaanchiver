package files

import (
	"io/fs"
	"os"
)

type FileSystem interface {
	ReadFile(filename string) ([]byte, error)
	WriteFile(filename string, data []byte, perm fs.FileMode) error
	Stat(filename string) (fs.FileInfo, error)
	Create(filename string) (*os.File, error)
	OpenFile(filename string, flag int, perm fs.FileMode) (*os.File, error)
	ReadDir(dirname string) ([]fs.DirEntry, error)
	Remove(filename string) error
	Rename(oldpath, newpath string) error
	Mkdir(dirname string, perm fs.FileMode) error
	MkdirAll(dirname string, perm fs.FileMode) error
}

type OSFileSystem struct{}

func NewOSFileSystem() *OSFileSystem {
	return &OSFileSystem{}
}

func (osfs *OSFileSystem) ReadFile(filename string) ([]byte, error) {
	return os.ReadFile(filename)
}

func (osfs *OSFileSystem) WriteFile(filename string, data []byte, perm fs.FileMode) error {
	return os.WriteFile(filename, data, perm)
}

func (osfs *OSFileSystem) Stat(filename string) (fs.FileInfo, error) {
	return os.Stat(filename)
}

func (osfs *OSFileSystem) Create(filename string) (*os.File, error) {
	return os.Create(filename)
}

func (osfs *OSFileSystem) OpenFile(filename string, flag int, perm fs.FileMode) (*os.File, error) {
	return os.OpenFile(filename, flag, perm)
}

func (osfs *OSFileSystem) ReadDir(dirname string) ([]fs.DirEntry, error) {
	return os.ReadDir(dirname)
}

func (osfs *OSFileSystem) Remove(filename string) error {
	return os.Remove(filename)
}

func (osfs *OSFileSystem) Rename(oldpath, newpath string) error {
	return os.Rename(oldpath, newpath)
}

func (osfs *OSFileSystem) Mkdir(dirname string, perm fs.FileMode) error {
	return os.Mkdir(dirname, perm)
}

func (osfs *OSFileSystem) MkdirAll(dirname string, perm fs.FileMode) error {
	return os.MkdirAll(dirname, perm)
}

// durableFS is a FileSystem whose writes can be flushed to the disk: OSFileSystem. writeAtomic uses
// it when there is one; a test's in-memory file system has nothing to flush.
type durableFS interface {
	WriteFileSynced(filename string, data []byte, perm fs.FileMode) error
	SyncDir(dirname string) error
}

// WriteFileSynced is WriteFile flushed to the disk before it returns.
func (osfs *OSFileSystem) WriteFileSynced(filename string, data []byte, perm fs.FileMode) error {
	f, err := os.OpenFile(filename, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// SyncDir flushes the folder's entries, which is what makes a rename in it survive a power loss.
func (osfs *OSFileSystem) SyncDir(dirname string) error {
	d, err := os.Open(dirname)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
