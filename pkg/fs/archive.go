package fs

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/aws/awserr"
	"github.com/aws/aws-sdk-go/service/s3"
)

// Object is a backend-relative regular object, including media and publication files.
type Object struct {
	Name       string    `json:"name"`
	Size       int64     `json:"size"`
	ModifiedAt time.Time `json:"modified_at"`
}

// ArchiveStorage exposes authenticated streaming reads, independent of public serving mode.
type ArchiveStorage interface {
	Storage
	ListObjects(context.Context) ([]Object, error)
	OpenObject(context.Context, string) (io.ReadCloser, error)
}

func validArchiveName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.Contains(name, "\\") && !strings.HasPrefix(name, "/") && !strings.HasPrefix(name, "../") && path.Clean(name) == name
}

func (l *Local) ListObjects(ctx context.Context) ([]Object, error) {
	objects := []Object{}
	err := filepath.WalkDir(l.rootDir, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("archive refuses symbolic link %s", name)
		}
		if entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("archive refuses non-regular file %s", name)
		}
		rel, err := filepath.Rel(l.rootDir, name)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if !validArchiveName(rel) {
			return fmt.Errorf("invalid archive path")
		}
		objects = append(objects, Object{Name: rel, Size: info.Size(), ModifiedAt: info.ModTime().UTC()})
		return nil
	})
	if os.IsNotExist(err) {
		if _, rootErr := os.Stat(l.rootDir); os.IsNotExist(rootErr) {
			return []Object{}, nil
		}
	}
	sort.Slice(objects, func(i, j int) bool { return objects[i].Name < objects[j].Name })
	return objects, err
}

func (l *Local) OpenObject(ctx context.Context, name string) (io.ReadCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !validArchiveName(name) {
		return nil, fmt.Errorf("invalid archive path")
	}
	root, err := os.OpenRoot(l.rootDir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	file, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, err
	}
	if !info.Mode().IsRegular() {
		file.Close()
		return nil, fmt.Errorf("archive object is not a regular file")
	}
	return file, nil
}

func (s *S3) ListObjects(ctx context.Context) ([]Object, error) {
	prefix := s.buildKey("")
	if prefix == "." {
		prefix = ""
	}
	if prefix != "" && !strings.HasSuffix(prefix, "/") {
		prefix += "/"
	}
	objects := []Object{}
	err := s.api.ListObjectsV2PagesWithContext(ctx, &s3.ListObjectsV2Input{Bucket: &s.bucket, Prefix: aws.String(prefix)}, func(page *s3.ListObjectsV2Output, _ bool) bool {
		for _, item := range page.Contents {
			key := aws.StringValue(item.Key)
			if !strings.HasPrefix(key, prefix) {
				continue
			}
			name := strings.TrimPrefix(key, prefix)
			if strings.HasSuffix(name, "/") {
				continue
			}
			objects = append(objects, Object{Name: name, Size: aws.Int64Value(item.Size), ModifiedAt: aws.TimeValue(item.LastModified).UTC()})
		}
		return true
	})
	if err != nil {
		return nil, err
	}
	for _, object := range objects {
		if !validArchiveName(object.Name) {
			return nil, fmt.Errorf("invalid archive object name")
		}
	}
	sort.Slice(objects, func(i, j int) bool { return objects[i].Name < objects[j].Name })
	return objects, nil
}

func (s *S3) OpenObject(ctx context.Context, name string) (io.ReadCloser, error) {
	if !validArchiveName(name) {
		return nil, fmt.Errorf("invalid archive path")
	}
	key := s.buildKey(name)
	object, err := s.api.GetObjectWithContext(ctx, &s3.GetObjectInput{Bucket: &s.bucket, Key: &key})
	if err != nil {
		if code, ok := err.(awserr.Error); ok && (code.Code() == s3.ErrCodeNoSuchKey || code.Code() == "NotFound") {
			return nil, os.ErrNotExist
		}
		return nil, err
	}
	return object.Body, nil
}
